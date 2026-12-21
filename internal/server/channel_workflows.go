package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"io"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/sdk/relay"
)

// The same transaction that changes the flow creates its delivery records.
// Never materialize a report or an approver key in a group conversation.
func (a *App) queueChannelFlow(tx *gorm.DB, x flowRun, c flowContext, review bool) error {
	if !a.hasChannels() {
		return nil
	}
	ids := map[int64]int64{x.OwnerID: x.ID}
	topic := "report"
	q := tx.Where("enabled AND bound_at IS NOT NULL AND remote_user<>''")
	if review {
		topic = "review"
		q = q.Where("reviews AND owner_id<>?", x.OwnerID)
	} else {
		users := []int64{x.OwnerID}
		if len(c.Version.Recipients) > 0 {
			var children []flowRun
			if e := tx.Where("origin_id=? AND state='succeeded'", x.ID).Find(&children).Error; e != nil {
				return e
			}
			for _, v := range children {
				ids[v.OwnerID] = v.ID
				users = append(users, v.OwnerID)
			}
		}
		q = q.Where("reports AND owner_id IN ?", users)
	}
	var links []imLink
	if e := q.Order("id").Find(&links).Error; e != nil {
		return e
	}
	for _, l := range links {
		id := ids[l.OwnerID]
		u, e := flowUser(tx, l.OwnerID, l.OwnerRevision)
		if e != nil {
			if businessFailure(e) {
				continue
			}
			return e
		}
		if _, e := a.channelActor(u, l); e != nil {
			continue
		}
		if review {
			if !mayReview(u, c.Owner, c.Version) {
				continue
			}
			id = x.ID
		}
		if id <= 0 {
			continue
		}
		key := tokenHash(config.Random(32))
		row := imMessage{Alias: l.Alias, LinkID: l.ID, EventKey: key, Digest: key, Topic: topic, State: "queued", NextAt: time.Now(), WorkflowID: &id}
		if e := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; e != nil {
			return e
		}
	}
	return nil
}
func (a *App) deliveryCard(tx *gorm.DB, u core.Actor, l imLink, m imMessage) (*relay.Card, string, error) {
	var x flowRun
	if m.WorkflowID == nil {
		return nil, "", core.Denied
	}
	if e := tx.First(&x, *m.WorkflowID).Error; e != nil {
		return nil, "", e
	}
	review := m.Topic == "review"
	c, e := flowContextFor(tx, x, review)
	if e != nil {
		return nil, "", e
	}
	jobs, e := flowTasks(tx, x)
	if e != nil {
		return nil, "", e
	}
	if e := a.checkTasks(tx, c, jobs); e != nil {
		return nil, "", e
	}
	card := &relay.Card{Kind: m.Topic, RunID: x.ID}
	tab, text := "mine", "报告已生成，请登录知衡查看。"
	if review {
		exp := x.CreatedAt.Add(24 * time.Hour)
		if !l.Reviews || x.State != "review" || x.OriginID != nil || time.Now().After(exp) || !mayReview(u, c.Owner, c.Version) {
			return nil, "", core.Denied
		}
		tab = "review"
		card.Ticket = m.EventKey
		card.ExpiresAt = &exp
		card.Choices = []string{"approve", "reject"}
		card.Recipients = len(c.Version.Spec.Recipients)
		text = fmt.Sprintf("工作流 %d 待审批，涉及 %d 名收件人。请先查看任务和接收范围，再选择批准或驳回。", x.ID, card.Recipients)
	} else {
		if !l.Reports || x.State != "succeeded" || u.ID != x.OwnerID || u.Revision != x.UserRevision {
			return nil, "", core.Denied
		}
		if x.OriginID != nil {
			tab = "inbox"
			if !u.Can("ai:flow:receive") {
				return nil, "", core.Denied
			}
		}
	}
	card.URL = fmt.Sprintf("%s/workflows?tab=%s&run=%d&space=%d", a.Cfg.PublicURL, tab, x.ID, a.spaceID)
	return card, text, nil
}

// A decision is signed over the exact body and only accepted from the bound
// user of the robot. The original review transaction remains authoritative.
func (a *App) channelDecision(r *request) (any, error) {
	alias := r.Param("alias")
	c, ok := a.Cfg.Services.Channels[alias]
	if !ok || c.Native != nil || c.SpaceID != a.spaceID || r.GetHeader("Cookie") != "" || r.GetHeader("Authorization") != "" || !a.limiter.Take("im-decision:"+r.ClientIP(), 180, time.Minute) {
		return nil, core.Denied
	}
	raw, e := io.ReadAll(io.LimitReader(r.Request.Body, 4097))
	if e != nil || len(raw) > 4096 || !relay.Valid(c.InKey(), r.Request.Header, relay.Prefix(a.spaceID, alias), raw, time.Now()) {
		return nil, core.Denied
	}
	var p relay.Decision
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.AppID != c.AppID || p.Tenant != c.Tenant || len(p.Ticket) != 64 || p.Sender == "" {
		return nil, core.Denied
	}
	digest := tokenHash(core.JSON(p))
	var stopped []int64
	e = r.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338111)").Error; e != nil {
			return e
		}
		var row imMessage
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("alias=? AND topic='review' AND event_key=? AND state IN ('sending','delivered')", alias, p.Ticket).Take(&row).Error; e != nil || row.WorkflowID == nil {
			return core.Denied
		}
		var l imLink
		if e := tx.Where("enabled AND reviews AND alias=? AND remote_user=? AND bound_at IS NOT NULL", alias, p.Sender).First(&l, row.LinkID).Error; e != nil {
			return core.Denied
		}
		u, e := flowUser(tx, l.OwnerID, l.OwnerRevision)
		if e != nil {
			return core.Denied
		}
		if _, e := a.channelActor(u, l); e != nil {
			return e
		}
		if row.Answered != "" {
			if row.Answered == digest {
				return nil
			}
			return core.Conflict
		}
		actor := *r
		actor.Actor = u
		if e := a.decideFlow(tx, &actor, *row.WorkflowID, p.Decision, p.Reason, &stopped); e != nil {
			return e
		}
		if e := tx.Model(&row).Update("answered", digest).Error; e != nil {
			return e
		}
		return actor.Audit(tx, "im.decision", fmt.Sprintf("%s · #%d", alias, *row.WorkflowID))
	})
	if e == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return obj{"ok": true}, e
}
