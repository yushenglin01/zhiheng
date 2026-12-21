package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type queuedTurn struct {
	ID            int64     `json:"id"`
	ThreadID      int64     `json:"threadId"`
	AnchorID      int64     `json:"anchorId"`
	OwnerID       int64     `json:"-"`
	OwnerRevision int64     `json:"-"`
	PublicKey     string    `json:"-"`
	Question      string    `json:"question"`
	RequestID     string    `json:"-"`
	State         string    `json:"state"`
	RunID         *int64    `json:"runId,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (queuedTurn) TableName() string { return "ai_thread_queue" }
func lastTurn(tx *gorm.DB, id int64) (AgentRun, error) {
	var d AgentRun
	e := tx.Where("thread_id=? AND NOT hidden", id).Order("id DESC").First(&d).Error
	return d, e
}
func (a *App) threadQueue(r *request) (any, error) {
	t, e := a.getThread(r.DB, r.Actor, r.ID(), false)
	if e != nil {
		return nil, e
	}
	if t.State == "trash" {
		return nil, core.Missing
	}
	last, e := lastTurn(r.DB, t.ID)
	if e != nil {
		return nil, e
	}
	if _, _, e := a.authorizeRun(r.DB, r.Actor, last); e != nil {
		return nil, e
	}
	rows := []queuedTurn{}
	if e := r.DB.Where("owner_id=? AND owner_revision=? AND thread_id=? AND (state='waiting' OR (state='blocked' AND updated_at>=?))", r.Actor.ID, r.Actor.Revision, t.ID, last.CreatedAt).Order("id").Limit(20).Find(&rows).Error; e != nil {
		return nil, e
	}
	return obj{"latest": last.ID, "items": rows}, store.Fresh(r.DB, r.Actor)
}
func (a *App) enqueueTurn(r *request) (any, error) {
	var p struct {
		Key      string `json:"key"`
		Question string `json:"question"`
		AnchorID int64  `json:"anchorId"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	p.Question = strings.TrimSpace(p.Question)
	if r.Token != nil || !jobID.MatchString(p.Key) || p.AnchorID <= 0 || p.Question == "" || strings.ContainsRune(p.Question, 0) || utf8.RuneCountInString(p.Question) > 4000 {
		return nil, core.Bad("请填写有效追问和本轮编号")
	}
	if !a.limiter.Take("agent:"+r.Actor.Login, 30, time.Minute) {
		return nil, core.Fail(429, "发起过于频繁，请稍后再试")
	}
	var q queuedTurn
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		free, e := lockQueue(tx, r.Actor.ID)
		if e != nil {
			return e
		}
		t, e := a.getThread(tx, r.Actor, r.ID(), true)
		if e != nil {
			return e
		}
		if t.State != "open" {
			return core.Conflict
		}
		err := tx.Where("owner_id=? AND public_key=?", r.Actor.ID, p.Key).First(&q).Error
		if err == nil {
			if q.ThreadID != t.ID || q.Question != p.Question || q.AnchorID != p.AnchorID {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		d, e := lastTurn(tx, t.ID)
		if e != nil {
			return e
		}
		if d.ID != p.AnchorID || d.Kind != "chat" && d.Kind != "data" || d.State != "running" && d.State != "queued" && d.State != "pending" {
			return core.Conflict
		}
		if d.Kind == "data" && !core.Text(p.Question, 700) {
			return core.Bad("问数追问最多 700 字，限单行")
		}
		if _, _, e = a.authorizeRun(tx, r.Actor, d); e != nil {
			return e
		}
		var n int64
		if e = tx.Model(&queuedTurn{}).Where("owner_id=? AND state='waiting'", r.Actor.ID).Count(&n).Error; e != nil {
			return e
		}
		if n >= int64(min(free, 8)) {
			return core.Fail(429, "待处理追问已达上限")
		}
		q = queuedTurn{ThreadID: t.ID, AnchorID: d.ID, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, PublicKey: p.Key, Question: p.Question, RequestID: r.RID, State: "waiting"}
		if e := tx.Create(&q).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.thread.enqueue", fmt.Sprintf("#%d · #%d", t.ID, q.ID))
	})
	return q, e
}
func (a *App) cancelQueuedTurn(r *request) (any, error) {
	var p struct {
		ID int64 `json:"id"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		t, e := a.getThread(tx, r.Actor, r.ID(), true)
		if e != nil {
			return e
		}
		res := tx.Model(&queuedTurn{}).Where("thread_id=? AND owner_id=? AND id=? AND state IN ('waiting','blocked')", t.ID, r.Actor.ID, p.ID).Update("state", "cancelled")
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "ai.thread.dequeue", fmt.Sprint(p.ID))
	})
}

func (a *App) followupLoop(ctx context.Context) {
	tick := time.NewTicker(650 * time.Millisecond)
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
		if e := a.dispatchTurn(a.DB.WithContext(ctx)); e != nil && ctx.Err() == nil {
			slog.Warn("followup iteration failed", "type", fmt.Sprintf("%T", e))
		}
	}
}

func (a *App) dispatchTurn(db *gorm.DB) error {
	var q queuedTurn
	// Find eligible work without holding a row lock. Acquire all locks in the
	// same subject → thread → item order used by normal submissions.
	if e := db.Where(`state='waiting' AND NOT EXISTS(SELECT 1 FROM ai_runs a WHERE a.thread_id=ai_thread_queue.thread_id AND NOT a.hidden AND a.state IN ('pending','queued','running'))`).Order("updated_at,id").Limit(1).Find(&q).Error; e != nil || q.ID == 0 {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		free, e := lockQueue(tx, q.OwnerID)
		if e != nil {
			return e
		}
		var t thread
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, q.ThreadID).Error; e != nil {
			return e
		}
		var item queuedTurn
		err := tx.Where("thread_id=? AND state='waiting'", t.ID).Order("id").Limit(1).Find(&item).Error
		if err != nil || item.ID == 0 {
			return err
		}
		if free == 0 {
			return tx.Model(&queuedTurn{}).Where("thread_id=? AND state='waiting'", t.ID).Update("updated_at", time.Now()).Error
		}
		stop := func(cause error) error {
			if cause != nil && !businessFailure(cause) && !errors.Is(cause, gorm.ErrRecordNotFound) {
				return cause
			}
			return tx.Model(&queuedTurn{}).Where("thread_id=? AND state='waiting'", t.ID).Update("state", "blocked").Error
		}
		q = item
		d, e := lastTurn(tx, t.ID)
		if e != nil {
			return stop(e)
		}
		if d.State == "queued" || d.State == "pending" || d.State == "running" {
			return nil
		}
		if d.State != "succeeded" || d.ID < q.AnchorID || t.State != "open" || q.OwnerID != t.OwnerID || q.OwnerRevision != t.OwnerRevision || time.Since(q.CreatedAt) > 24*time.Hour {
			return stop(nil)
		}
		u, e := flowUser(tx, q.OwnerID, q.OwnerRevision)
		if e != nil {
			return stop(e)
		}
		if _, _, e := a.authorizeRun(tx, u, d); e != nil {
			return stop(e)
		}
		p := runInput{ThreadID: &t.ID, OverrideID: t.OverrideID, PreviousID: &d.ID, SkillID: t.SkillID, Question: q.Question, SourceID: t.SourceID, Effort: d.Effort, Key: "follow_" + tokenHash(q.PublicKey)[:40]}
		if d.MemoryRefs != "" && json.Unmarshal([]byte(d.MemoryRefs), &p.Memories) != nil {
			return stop(core.Conflict)
		}
		var next AgentRun
		if e := a.prepareRun(tx, u, t.AgentID, q.RequestID, p, &next); e != nil {
			return stop(e)
		}
		if e := tx.Create(&next).Error; e != nil {
			return e
		}
		t.Revision++
		if e := tx.Save(&t).Error; e != nil {
			return e
		}
		q.State = "dispatched"
		q.RunID = &next.ID
		if e := tx.Save(&q).Error; e != nil {
			return e
		}
		return store.Audit(tx, u, "ai.thread.dispatch", fmt.Sprintf("#%d · #%d", q.ID, next.ID), next.State, q.RequestID)
	})
}
