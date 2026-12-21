package server

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"slices"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/rules"
	"zhiheng/internal/store"
)

// Keep fan-out local to the subject receiving the message. The event record
// is durably enqueued before ACK. A provider retry can never change its text.
func enqueueSignal(tx *gorm.DB, t autoTrigger, origin string, e rules.Event, parents []int64) (int64, error) {
	key := tokenHash(core.JSON([]any{origin, e.Topic, e.EventID}))
	digest := tokenHash(core.JSON(e))
	x := eventReceipt{TriggerID: t.ID, Revision: t.Revision, EventKey: key, Digest: digest, Origin: origin, Body: e, Chain: append(slices.Clone(parents), t.ID), Target: t.Spec.Target, State: "queued"}
	if len(parents) >= 5 || slices.Contains(parents, t.ID) {
		now := time.Now()
		x.EndedAt = &now
		x.State = "loop"
		x.Issue = "已拦截重复或超过五层的触发链"
		x.Body = rules.Event{}
	}
	q := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "trigger_id"}, {Name: "event_key"}}, DoNothing: true}).Create(&x)
	if q.Error != nil {
		return 0, q.Error
	}
	if q.RowsAffected == 1 {
		return x.ID, nil
	}
	var prior eventReceipt
	if e := tx.Select("id,digest").Where("trigger_id=? AND event_key=?", t.ID, key).First(&prior).Error; e != nil {
		return 0, e
	}
	if prior.Digest != digest {
		return 0, core.Conflict
	}
	return prior.ID, nil
}
func emitPrivate(tx *gorm.DB, owner int64, origin string, e rules.Event, parents []int64) ([]int64, error) {
	var items []autoTrigger
	q := tx.Where("enabled AND NOT archived")
	if owner > 0 {
		q = q.Where("owner_id=?", owner)
	} else if e.Topic != "agent_lifecycle" {
		return nil, core.Denied
	}
	if e.Topic == "agent_lifecycle" || e.Topic == "workflow_completion" {
		q = q.Where("pattern=?", e.Topic)
	} else {
		q = q.Where("pattern IN ('channel_message','content_match','webhook')")
	}
	if err := q.Order("id").Find(&items).Error; err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, t := range items {
		if !t.Spec.Filter.Match(t.Pattern, e) {
			continue
		}
		if e.Topic == "agent_lifecycle" {
			u, err := flowUser(tx, t.OwnerID, t.OwnerRevision)
			if err != nil || !agentAllowed(u, e.RefID, "ai:agent:view") || !agentAllowed(u, e.RefID, "ai:trigger:run") {
				continue
			}
		}
		id, err := enqueueSignal(tx, t, origin, e, parents)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}
func emitEmployee(tx *gorm.DB, d *Definition, phase string) error {
	_, e := emitPrivate(tx, 0, "employee", rules.Event{Message: rules.Message{Topic: "agent_lifecycle", EventID: fmt.Sprintf("%d-%d-%s", d.ID, d.Revision, phase)}, RefID: d.ID, Phase: phase}, nil)
	return e
}
func emitCompletion(tx *gorm.DB, x *flowRun) error {
	if x.OriginID != nil {
		return nil
	}
	var prev []int64
	if x.TriggerKind == "event" {
		var link eventReceipt
		if e := tx.Select("chain").Where("target='flow' AND state='sent' AND result_id=?", x.ID).Take(&link).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return nil
			}
			return e
		}
		prev = link.Chain
	}
	phase := "succeeded"
	if x.State != "succeeded" {
		phase = "failed"
	}
	if e := queueNotice(tx, x.OwnerID, "workflow.finished", x.ID, phase, ""); e != nil {
		return e
	}
	_, e := emitPrivate(tx, x.OwnerID, "flow", rules.Event{Message: rules.Message{EventID: fmt.Sprint(x.ID), Topic: "workflow_completion"}, RefID: x.FlowID, Phase: phase}, prev)
	return e
}
func (a *App) eventLoop(ctx context.Context) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !a.ready.Load() {
			continue
		}
		db := a.DB.WithContext(ctx)
		if e := a.tickRules(db); e != nil && ctx.Err() == nil {
			slog.Warn("cron reconciliation failed", "type", fmt.Sprintf("%T", e))
		}
		for i := 0; i < 12 && ctx.Err() == nil; i++ {
			more, e := a.nextEvent(db)
			if e != nil && ctx.Err() == nil {
				slog.Warn("event dispatch failed", "type", fmt.Sprintf("%T", e))
			}
			if e != nil || !more {
				break
			}
		}
	}
}
func (a *App) tickRules(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var items []autoTrigger
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("enabled AND NOT archived AND pattern='cron' AND next_at<=now()").Order("next_at,id").Limit(24).Find(&items).Error; e != nil {
			return e
		}
		for _, t := range items {
			now := time.Now()
			next, e := t.Spec.Filter.Next(now)
			if e != nil {
				if e = tx.Model(&t).Updates(obj{"enabled": false, "issue": "请重新设置定时规则", "next_at": nil}).Error; e != nil {
					return e
				}
				continue
			}
			event := rules.Event{Message: rules.Message{Topic: "cron", EventID: fmt.Sprint(t.NextAt.Unix())}}
			if _, e = enqueueSignal(tx, t, "cron", event, nil); e != nil {
				return e
			}
			if e = tx.Model(&t).UpdateColumn("next_at", next).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
func (a *App) nextEvent(db *gorm.DB) (bool, error) {
	var x eventReceipt
	err := db.Transaction(func(tx *gorm.DB) error {
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state='queued'").Order("id").First(&x).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		var t autoTrigger
		if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, x.TriggerID).Error; e != nil {
			return e
		}
		now := time.Now()
		rid := fmt.Sprintf("event-%d", x.ID)
		finish := func(state, issue string) error {
			x.State = state
			x.Issue = issue
			x.EndedAt = &now
			x.Body = rules.Event{}
			if e := tx.Save(&x).Error; e != nil {
				return e
			}
			return store.Audit(tx, core.Actor{ID: t.OwnerID, Name: "触发器"}, "ai.trigger.dispatch", fmt.Sprintf("#%d · #%d", t.ID, x.ID), state, rid)
		}
		if !a.currentSignal(tx, x.Origin, t.OwnerID) {
			return finish("stale", "私聊渠道已解除绑定或授权变更")
		}
		if t.Archived || !t.Enabled || t.Revision != x.Revision || now.Sub(x.CreatedAt) > 24*time.Hour {
			return finish("stale", "规则已变更或事件已过期")
		}
		if t.LastAt != nil && now.Sub(*t.LastAt) < time.Duration(t.Spec.Filter.Cooldown)*time.Second {
			return finish("cooldown", "冷却期间已跳过")
		}
		var count int64
		if e := tx.Model(&eventReceipt{}).Where("trigger_id=? AND state='sent' AND ended_at>now()-interval '1 minute'", t.ID).Count(&count).Error; e != nil {
			return e
		}
		if count >= int64(t.Spec.Filter.Rate) {
			return finish("limited", "已达到每分钟限额")
		}
		var result int64
		e = tx.Transaction(func(inner *gorm.DB) error {
			u, e := flowUser(inner, t.OwnerID, t.OwnerRevision)
			if e != nil {
				return e
			}
			if !u.Can("ai:trigger:run") || x.Origin == "hook" && !u.Can("ai:trigger:hook") || x.Origin == "business" && !u.Can("ai:trigger:emit") {
				return core.Denied
			}
			if e = store.Fresh(inner, u); e != nil {
				return e
			}
			result, e = a.dispatchEvent(inner, u, t, x, rid)
			return e
		})
		if e != nil {
			if !businessFailure(e) {
				return e
			}
			status, _ := core.Public(e)
			issue := "事件输入与目标不匹配，未执行"
			if status == 429 {
				issue = "目标队列已满，未提交"
			} else if status != 400 {
				issue = "授权、目标或发布版本已变化，已暂停"
				if e = tx.Model(&t).Updates(obj{"enabled": false, "secret_hash": "", "next_at": nil, "issue": issue, "revision": t.Revision + 1}).Error; e != nil {
					return e
				}
			}
			return finish("failed", issue)
		}
		x.ResultID = result
		if e = tx.Model(&t).UpdateColumns(obj{"last_at": now, "issue": ""}).Error; e != nil {
			return e
		}
		return finish("sent", "")
	})
	return x.ID != 0, err
}
