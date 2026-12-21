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
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/dispatch"
)

var noticeTopics = []string{"agent.finished", "workflow.finished", "board.finished", "media.finished", "business.event"}

type subscription struct {
	ID            int64     `json:"id"`
	OwnerID       int64     `json:"-"`
	OwnerRevision int64     `json:"-"`
	Alias         string    `json:"alias"`
	Stamp         string    `json:"-"`
	Topics        []string  `json:"topics" gorm:"serializer:json;type:jsonb"`
	Enabled       bool      `json:"enabled"`
	Available     bool      `json:"available" gorm:"-"`
	CreatedAt     time.Time `json:"createdAt"`
}

func (subscription) TableName() string { return "dev_subscriptions" }

type notice struct {
	ID             int64     `json:"id"`
	SubscriptionID int64     `json:"subscriptionId"`
	Topic          string    `json:"topic"`
	RefID          int64     `json:"refId"`
	Phase          string    `json:"phase"`
	EventKey       string    `json:"-"`
	State          string    `json:"state"`
	Attempts       int       `json:"attempts"`
	HTTPCode       int       `json:"httpCode"`
	NextAt         time.Time `json:"nextAt"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

func (notice) TableName() string { return "dev_outbox" }

// Enqueue status metadata in the original transaction. Neither the question,
// event content, name, SQL, credentials nor results are part of this table.
func queueNotice(tx *gorm.DB, owner int64, topic string, ref int64, phase, key string) error {
	digest := tokenHash(fmt.Sprintf("%s/%d/%s/%s", topic, ref, phase, key))
	return tx.Exec(`INSERT INTO dev_outbox(subscription_id,topic,ref_id,phase,event_key)
 SELECT s.id,?,?,?,? FROM dev_subscriptions s JOIN users u ON u.id=s.owner_id
 WHERE s.enabled AND s.owner_id=? AND s.owner_revision=u.revision AND s.topics @> ?::jsonb
 ON CONFLICT(subscription_id,event_key) DO NOTHING`, topic, ref, phase, digest, owner, core.JSON([]string{topic})).Error
}
func (a *App) target(u core.Actor, s subscription) (config.Webhook, bool) {
	h, ok := a.Cfg.Services.Hooks[s.Alias]
	return h, ok && s.Enabled && s.OwnerID == u.ID && s.OwnerRevision == u.Revision && u.Can(hookCode) && h.Allows(u) && s.Stamp == tokenHash(core.JSON(h))
}
func (a *App) listHooks(r *request) (obj, error) {
	dest := map[string]string{}
	if r.Actor.Can(hookCode) {
		for k, h := range a.Cfg.Services.Hooks {
			if h.Allows(r.Actor) {
				dest[k] = h.Name
			}
		}
	}
	items := []subscription{}
	if e := r.DB.Where("owner_id=?", r.Actor.ID).Order("enabled DESC,id DESC").Limit(100).Find(&items).Error; e != nil {
		return nil, e
	}
	for i, s := range items {
		_, items[i].Available = a.target(r.Actor, s)
	}
	return obj{"items": items, "targets": dest, "topics": noticeTopics}, nil
}
func (a *App) subscribe(r *request) (any, error) {
	var p struct {
		Alias  string   `json:"alias"`
		Topics []string `json:"topics"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	h, ok := a.Cfg.Services.Hooks[p.Alias]
	if !ok || !h.Allows(r.Actor) {
		return nil, core.Denied
	}
	if len(p.Topics) == 0 || len(p.Topics) > len(noticeTopics) {
		return nil, core.Bad("请选择订阅事件")
	}
	for i, t := range p.Topics {
		if !slices.Contains(noticeTopics, t) || slices.Contains(p.Topics[:i], t) {
			return nil, core.Bad("事件类型无效或重复")
		}
	}
	s := subscription{Alias: p.Alias, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, Topics: p.Topics, Stamp: tokenHash(core.JSON(h)), Enabled: true, Available: true}
	err := r.manage(func(tx *gorm.DB) error {
		if e := tx.Create(&s).Error; e != nil {
			return e
		}
		return r.Audit(tx, "developer.subscribe", s.Alias)
	})
	return s, err
}
func (a *App) unsubscribe(r *request) (any, error) {
	e := r.manage(func(tx *gorm.DB) error {
		res := tx.Model(&subscription{}).Where("owner_id=? AND id=? AND enabled", r.Actor.ID, r.ID()).Update("enabled", false)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Missing
		}
		if e := tx.Model(&notice{}).Where("subscription_id=? AND state IN ('queued','sending')", r.ID()).Update("state", "cancelled").Error; e != nil {
			return e
		}
		return r.Audit(tx, "developer.unsubscribe", fmt.Sprint(r.ID()))
	})
	return obj{"ok": true}, e
}
func (a *App) hookHistory(r *request) (any, error) {
	var s subscription
	if err := r.DB.Where("owner_id=?", r.Actor.ID).First(&s, r.ID()).Error; err != nil {
		return nil, err
	}
	rows := []notice{}
	e := r.DB.Where("subscription_id=?", s.ID).Order("id DESC").Limit(80).Find(&rows).Error
	return rows, e
}
func (a *App) testHook(r *request) (any, error) {
	if !a.limiter.Take("testhook:"+r.Actor.Login, 6, time.Minute) {
		return nil, core.Fail(429, "请稍后再测试")
	}
	n := notice{SubscriptionID: r.ID(), EventKey: config.Random(32), Topic: "control.test", Phase: "test", State: "queued", NextAt: time.Now()}
	err := r.manage(func(tx *gorm.DB) error {
		var s subscription
		if e := tx.Where("owner_id=?", r.Actor.ID).First(&s, r.ID()).Error; e != nil {
			return e
		}
		if _, ok := a.target(r.Actor, s); !ok {
			return core.Denied
		}
		if e := tx.Create(&n).Error; e != nil {
			return e
		}
		return r.Audit(tx, "developer.test", s.Alias)
	})
	return n, err
}
func (a *App) retryHook(r *request) (any, error) {
	if !a.limiter.Take("retryhook:"+r.Actor.Login, 12, time.Minute) {
		return nil, core.Fail(429, "请稍后再试")
	}
	e := r.manage(func(tx *gorm.DB) error {
		var n notice
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("state='failed'").First(&n, r.ID()).Error; e != nil {
			return e
		}
		var s subscription
		if e := tx.Where("owner_id=?", r.Actor.ID).First(&s, n.SubscriptionID).Error; e != nil {
			return e
		}
		if _, ok := a.target(r.Actor, s); !ok {
			return core.Denied
		}
		// A manual replay retains the same receiver idempotency key and attempt log.
		if e := tx.Model(&n).Updates(obj{"state": "queued", "next_at": time.Now()}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "developer.retry", fmt.Sprint(n.ID))
	})
	return obj{"ok": true}, e
}
func (a *App) noticeLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if !a.ready.Load() {
			continue
		}
		for i := 0; i < 12 && ctx.Err() == nil; i++ {
			found, e := a.deliverNotice(ctx)
			if e != nil && ctx.Err() == nil {
				slog.Warn("notice worker", "type", fmt.Sprintf("%T", e))
			}
			if !found || e != nil {
				break
			}
		}
	}
}
func (a *App) deliverNotice(ctx context.Context) (bool, error) {
	var n notice
	db := a.DB.WithContext(ctx)
	err := db.Transaction(func(tx *gorm.DB) error {
		q := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("state IN ('queued','sending') AND next_at<=now()").Order("next_at,id")
		if e := q.Take(&n).Error; e != nil {
			return e
		}
		n.Attempts++
		return tx.Model(&n).Updates(obj{"state": "sending", "attempts": n.Attempts, "next_at": time.Now().Add(45 * time.Second)}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var s subscription
	if e := db.First(&s, n.SubscriptionID).Error; e != nil {
		return true, e
	}
	u, e := flowUser(db, s.OwnerID, s.OwnerRevision)
	if e != nil && !errors.Is(e, core.Denied) && !errors.Is(e, gorm.ErrRecordNotFound) {
		return true, e
	}
	code, state, delay := 0, "cancelled", time.Duration(0)
	if h, ok := a.target(u, s); e == nil && ok {
		secret, err := h.Secret()
		if err != nil {
			return true, err
		}
		stamp := n.CreatedAt.UTC().Format(time.RFC3339Nano)
		id := "msg_" + tokenHash(fmt.Sprintf("%d:%d:%s:%s", a.spaceID, n.ID, n.EventKey, stamp))[:32]
		body := core.JSON(obj{"type": n.Topic, "timestamp": stamp, "data": obj{"workspaceId": a.spaceID, "id": n.RefID, "phase": n.Phase}})
		code = dispatch.Send(ctx, h.Endpoint, secret, id, []byte(body))
		state, delay = dispatch.Outcome(code, n.Attempts)
	}
	err = db.Model(&notice{}).Where("id=? AND state='sending' AND attempts=?", n.ID, n.Attempts).Updates(obj{"state": state, "http_code": code, "next_at": time.Now().Add(delay)}).Error
	return true, err
}
