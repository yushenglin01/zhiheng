package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func (a *App) monitorLoop(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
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
		for n := 0; n < 12 && ctx.Err() == nil; n++ {
			m, e := claimMonitor(a.DB.WithContext(ctx), nil, 0, 0)
			if e != nil {
				slog.Warn("analytics queue unavailable", "type", fmt.Sprintf("%T", e))
				break
			}
			if m.ID == 0 {
				break
			}
			if err := a.runMonitor(ctx, m, "worker"); err != nil && ctx.Err() == nil {
				slog.Warn("analytics check deferred", "monitor", m.ID, "type", fmt.Sprintf("%T", err))
			}
		}
	}
}

// A short transaction claims the work. Attempt numbers fence an expired
// leader and version numbers fence concurrent edits and pauses.
func claimMonitor(db *gorm.DB, actor *core.Actor, id, version int64) (monitor, error) {
	var m monitor
	err := db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		q := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("enabled AND (lease_until IS NULL OR lease_until<=?)", now)
		if actor != nil {
			if id < 1 || version < 1 {
				return core.Conflict
			}
			q = mine(q, *actor).Where("id=? AND version=?", id, version)
		} else {
			q = q.Where("next_run_at<=?", now).Order("next_run_at,id")
		}
		if e := q.Limit(1).Find(&m).Error; e != nil {
			return e
		}
		if m.ID == 0 {
			if actor != nil {
				return core.Fail(409, "规则已变更、暂停或正在检查，请刷新后重试")
			}
			return nil
		}
		m.Attempt++
		lease := now.Add(4 * time.Minute)
		m.LeaseUntil = &lease
		return tx.Model(&m).UpdateColumns(obj{"attempt": m.Attempt, "lease_until": lease}).Error
	})
	return m, err
}

func claimed(db *gorm.DB, m monitor) *gorm.DB {
	return db.Model(&monitor{}).Where("id=? AND enabled AND version=? AND attempt=? AND lease_until>?", m.ID, m.Version, m.Attempt, time.Now())
}
func finishClaim(db *gorm.DB, m monitor, fields obj) error {
	fields["lease_until"] = nil
	res := claimed(db, m).UpdateColumns(fields)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return core.Conflict
	}
	return nil
}
func (a *App) runMonitor(ctx context.Context, m monitor, mode string) error {
	db := a.DB.WithContext(ctx)
	limit := 3 * time.Minute
	if mode == "manual" {
		limit = analysisTimeout
	}
	work, stop := context.WithTimeout(ctx, limit)
	defer stop()
	err := a.evaluateMonitor(work, a.DB.WithContext(work), m, mode)
	if err != nil && work.Err() != nil {
		err = work.Err()
	}
	if err == nil || ctx.Err() != nil {
		return err
	}
	code, _ := core.Public(err)
	fields := obj{"last_error": "数据暂不可用或日期未到齐，稍后自动重试", "next_run_at": time.Now().Add(5 * time.Minute)}
	if code == 403 || code == 400 || code == 404 || errors.Is(err, gorm.ErrRecordNotFound) {
		fields["enabled"] = false
		fields["last_error"] = "授权、负责人或看板口径已变更，已暂停，请重新确认"
	}
	if e := finishClaim(db, m, fields); e != nil {
		return e
	}
	return err
}

func (a *App) evaluateMonitor(ctx context.Context, db *gorm.DB, m monitor, mode string) error {
	owner, e := resolveMember(db, m.OwnerID, m.Revision)
	if e != nil {
		return e
	}
	req, e := m.request()
	if e != nil {
		return e
	}
	v, e := prepareAnalysis(db, owner, m.DashboardID, req, monitorActions(m.AssigneeID != nil)...)
	if e != nil {
		if code, _ := core.Public(e); code == 409 {
			return core.Bad("看板口径已变更，需重新确认规则")
		}
		return e
	}
	var assignee *core.Actor
	if m.AssigneeID != nil {
		assignee, e = monitorRecipient(db, v.User, v.Plan, *m.AssigneeID, m.AssigneeRevision)
		if e != nil {
			return e
		}
	}
	key := m.key(v.Plan)
	if m.LastKey == key {
		// Same immutable input. Check authorization and advance the schedule,
		// but don't query Rill, spend model quota or append another notification.
		now := time.Now()
		return finishClaim(db, m, obj{"next_run_at": nextCheck(now, m.Schedule), "last_run_at": now, "last_error": ""})
	}
	result, e := a.inspectPlan(ctx, db, v, req.Policy)
	if e != nil {
		return e
	}
	i := result.Insight
	var signals []string
	for _, s := range i.Signals {
		signals = append(signals, s.ID)
	}
	check := monitorCheck{MonitorID: m.ID, Fingerprint: key, Sources: core.JSON(v.Plan.Sources), FromDay: i.From, ToDay: i.To, Status: i.Status, Signals: strings.Join(signals, ","), Mode: mode}
	if i.Triggered() && assignee != nil && m.TaskID == nil {
		if v.holdDispatch(time.Now()) {
			check.Dispatch = "delayed"
		} else {
			// The narrower scope must trigger independently, not just have access to
			// the metric. Otherwise even a generic task could disclose another team's alert.
			target := v
			target.User = *assignee
			local, err := a.inspectPlan(ctx, db, target, req.Policy)
			if err != nil {
				return err
			}
			if local.Insight.Triggered() {
				check.Dispatch = "create"
			} else {
				check.Dispatch = "outside"
			}
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := lockAnalysis(tx, v, m.DashboardID, m.Generation, assignee); err != nil {
			return err
		}
		var locked monitor
		if e := claimed(tx, m).Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return core.Conflict
			}
			return e
		}
		var existing monitorCheck
		if err := tx.Where("monitor_id=? AND fingerprint=?", m.ID, key).Limit(1).Find(&existing).Error; err != nil {
			return err
		}
		now := time.Now()
		fields := obj{"next_run_at": nextCheck(now, m.Schedule), "last_run_at": now, "last_error": "", "last_key": key, "last_status": i.Status}
		if existing.ID != 0 {
			// Switching back to a previously evaluated policy is still a replay.
			fields["last_status"] = existing.Status
			if existing.Status == "alert" || existing.Status == "watch" {
				fields["active_since"], fields["task_id"] = existing.CreatedAt, existing.TaskID
			} else if existing.Status == "normal" {
				// A recovery can link back to the previous assignment in
				// history, but that task is no longer an open incident.
				fields["active_since"], fields["acknowledged_at"], fields["task_id"] = nil, nil, nil
			}
			return finishClaim(tx, m, fields)
		}
		if i.Triggered() {
			if m.ActiveSince == nil {
				fields["active_since"] = now
			}
			if m.LastStatus != i.Status {
				fields["acknowledged_at"] = nil
			}
			if m.TaskID != nil {
				check.TaskID, check.Dispatch = m.TaskID, "linked"
			} else if check.Dispatch == "create" && v.holdDispatch(now) {
				// A long calculation can cross a threshold.
				check.Dispatch = "delayed"
			} else if check.Dispatch == "create" {
				// A change to a rule must not duplicate an outstanding assignment.
				var open store.Task
				if err := tx.Table("tasks t").Select("t.id").Joins("JOIN analytics_checks c ON c.task_id=t.id").Where("c.monitor_id=? AND t.assignee_id=? AND t.stage IN ('open','returned','review')", m.ID, assignee.ID).Order("t.id DESC").Limit(1).Find(&open).Error; err != nil {
					return err
				}
				if open.ID != 0 {
					check.TaskID, check.Dispatch = &open.ID, "linked"
				} else {
					id, err := createFollowup(tx, m, v.Plan, v.User, *assignee)
					if err != nil {
						return err
					}
					check.TaskID, check.Dispatch = &id, "created"
				}
				fields["task_id"] = check.TaskID
			}
		} else if i.Status == "normal" && m.ActiveSince != nil {
			check.Recovered, check.TaskID = true, m.TaskID
			fields["active_since"], fields["acknowledged_at"], fields["task_id"] = nil, nil, nil
		}
		if err := tx.Create(&check).Error; err != nil {
			return err
		}
		if err := finishClaim(tx, m, fields); err != nil {
			return err
		}
		return store.Audit(tx, owner, "monitor.check", fmt.Sprintf("#%d · %s", m.ID, mode), "success", fmt.Sprintf("monitor-%d-%d", m.ID, m.Attempt))
	})
}
