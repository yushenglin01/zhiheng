package server

import (
	"crypto/rand"
	"crypto/subtle"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/rules"
)

type triggerSpec struct {
	Filter   rules.Filter      `json:"filter"`
	Target   string            `json:"target"`
	TargetID int64             `json:"targetId"`
	SkillID  int64             `json:"skillId,omitempty"`
	SourceID *int64            `json:"sourceId,omitempty"`
	Question string            `json:"question,omitempty"`
	Version  int64             `json:"version,omitempty"`
	Inputs   map[string]string `json:"inputs,omitempty"`
}
type autoTrigger struct {
	ID            int64       `json:"id"`
	Revision      int64       `json:"revision"`
	OwnerID       int64       `json:"-"`
	OwnerRevision int64       `json:"-"`
	Name          string      `json:"name"`
	Pattern       string      `json:"pattern"`
	Spec          triggerSpec `json:"spec" gorm:"serializer:json;type:jsonb"`
	Enabled       bool        `json:"enabled"`
	Archived      bool        `json:"-"`
	SecretHash    string      `json:"-"`
	Stamp         string      `json:"-"`
	HasToken      bool        `gorm:"-" json:"hasToken"`
	NextAt        *time.Time  `json:"nextAt,omitempty"`
	LastAt        *time.Time  `json:"lastAt,omitempty"`
	Issue         string      `json:"issue"`
	CreatedAt     time.Time   `json:"createdAt"`
	UpdatedAt     time.Time   `json:"updatedAt"`
}

func (autoTrigger) TableName() string { return "ai_triggers" }

type eventReceipt struct {
	ID        int64       `json:"id"`
	TriggerID int64       `json:"triggerId"`
	Revision  int64       `json:"revision"`
	EventKey  string      `json:"-"`
	Digest    string      `json:"-"`
	Origin    string      `json:"origin"`
	Body      rules.Event `json:"-" gorm:"serializer:json;type:jsonb"`
	Chain     []int64     `json:"-" gorm:"serializer:json;type:jsonb"`
	State     string      `json:"state"`
	Target    string      `json:"target"`
	ResultID  int64       `json:"resultId,omitempty"`
	Issue     string      `json:"issue"`
	CreatedAt time.Time   `json:"createdAt"`
	EndedAt   *time.Time  `json:"endedAt,omitempty"`
}

func (eventReceipt) TableName() string { return "ai_events" }
func (a *App) triggerRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai")
	for _, x := range []struct {
		method, path, action string
		fn                   endpoint
	}{
		{"GET", "/schedules", "view", a.scheduledWork}, {"POST", "/triggers/:id/run", "run", a.triggerNow},
		{"GET", "/triggers", "view", a.triggers}, {"POST", "/triggers", "run", a.saveTrigger}, {"PUT", "/triggers/:id", "run", a.saveTrigger},
		{"POST", "/triggers/preview", "run", a.previewTrigger}, {"POST", "/triggers/:id/enable", "run", a.enableTrigger}, {"DELETE", "/triggers/:id", "run", a.archiveTrigger},
		{"POST", "/triggers/:id/token", "hook", a.issueTriggerKey}, {"GET", "/triggers/:id/events", "view", a.triggerHistory},
		{"POST", "/events", "emit", a.emitMessage},
	} {
		g.Handle(x.method, x.path, a.wrap("ai:trigger:"+x.action, x.fn))
	}
	api.POST("/events/:id", a.wrap("public", a.receiveEvent))
}
func ownRules(db *gorm.DB, u core.Actor) *gorm.DB {
	return db.Where("owner_id=? AND NOT archived", u.ID)
}
func lockRule(tx *gorm.DB, r *request, rev int64) (autoTrigger, error) {
	var t autoTrigger
	e := ownRules(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, r.ID()).Error
	if e == nil && t.Revision != rev {
		return t, core.Conflict
	}
	return t, e
}
func (a *App) triggers(r *request) (any, error) {
	items := []autoTrigger{}
	if e := ownRules(r.DB, r.Actor).Order("id DESC").Find(&items).Error; e != nil {
		return nil, e
	}
	for i, x := range items {
		items[i].HasToken = x.SecretHash != ""
		if x.OwnerRevision != r.Actor.Revision {
			items[i].Issue = "账号权限已更新，请核对后重新启用"
		}
	}
	return items, nil
}
func (a *App) previewTrigger(r *request) (any, error) {
	var p struct {
		Filter  rules.Filter  `json:"filter"`
		Pattern string        `json:"pattern"`
		Message rules.Message `json:"message"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.Filter.Validate(p.Pattern); e != nil {
		return nil, e
	}
	next := time.Now()
	times := []time.Time{}
	if p.Pattern == "cron" {
		for i := 0; i < 5; i++ {
			v, e := p.Filter.Next(next)
			if e != nil {
				return nil, e
			}
			times = append(times, v)
			next = v
		}
	}
	return obj{"times": times, "match": p.Filter.Match(p.Pattern, rules.Event{Message: p.Message})}, nil
}
func (a *App) saveTrigger(r *request) (any, error) {
	var p struct {
		Revision int64       `json:"revision"`
		Name     string      `json:"name"`
		Pattern  string      `json:"pattern"`
		Spec     triggerSpec `json:"spec"`
		Enabled  bool        `json:"enabled"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Name, 48) {
		return nil, core.Bad("请填写触发器名称")
	}
	if e := p.Spec.Filter.Validate(p.Pattern); e != nil {
		return nil, e
	}
	var t autoTrigger
	err := r.manage(func(tx *gorm.DB) error {
		if r.Request.Method == "PUT" {
			prior, e := lockRule(tx, r, p.Revision)
			if e != nil {
				return e
			}
			t = prior
		} else {
			var n int64
			if e := ownRules(tx, r.Actor).Model(&autoTrigger{}).Count(&n).Error; e != nil {
				return e
			}
			if n >= 80 {
				return core.Bad("每人最多 80 条规则")
			}
		}
		t.Name = p.Name
		t.Pattern = p.Pattern
		t.Spec = p.Spec
		t.Enabled = p.Enabled
		t.OwnerID = r.Actor.ID
		t.OwnerRevision = r.Actor.Revision
		t.SecretHash = ""
		t.Stamp = ""
		t.NextAt = nil
		t.Issue = ""
		t.Revision++
		if e := a.checkTrigger(tx, r.Actor, &t); e != nil {
			return e
		}
		if e := tx.Save(&t).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.trigger.save", fmt.Sprint(t.ID))
	})
	return t, err
}
func (a *App) enableTrigger(r *request) (any, error) {
	var p struct {
		Revision int64 `json:"revision"`
		Enabled  bool  `json:"enabled"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var t autoTrigger
	err := r.manage(func(tx *gorm.DB) error {
		v, e := lockRule(tx, r, p.Revision)
		if e != nil {
			return e
		}
		t = v
		t.Revision++
		t.SecretHash = ""
		t.Enabled = p.Enabled
		t.NextAt = nil
		t.Issue = ""
		if t.Enabled {
			t.OwnerRevision = r.Actor.Revision
			t.Stamp = ""
			if e = a.checkTrigger(tx, r.Actor, &t); e != nil {
				return e
			}
		}
		if e = tx.Save(&t).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.trigger.enable", fmt.Sprintf("%d · %t", t.ID, t.Enabled))
	})
	return t, err
}
func (a *App) archiveTrigger(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		t, e := lockRule(tx, r, rev)
		if e != nil {
			return e
		}
		if e = tx.Model(&t).Updates(obj{"enabled": false, "archived": true, "next_at": nil, "secret_hash": "", "revision": t.Revision + 1}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.trigger.archive", fmt.Sprint(t.ID))
	})
}
func (a *App) issueTriggerKey(r *request) (any, error) {
	var p struct {
		Revision int64 `json:"revision"`
		Revoke   bool  `json:"revoke"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var token string
	err := r.manage(func(tx *gorm.DB) error {
		t, e := lockRule(tx, r, p.Revision)
		if e != nil {
			return e
		}
		if !t.Enabled || t.OwnerRevision != r.Actor.Revision || !rules.External(t.Pattern) {
			return core.Denied
		}
		t.SecretHash = ""
		if !p.Revoke {
			token = rand.Text()
			t.SecretHash = tokenHash(token)
		}
		t.Revision++
		if e = tx.Save(&t).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.trigger.credential", fmt.Sprintf("%d · revoke=%t", t.ID, p.Revoke))
	})
	return obj{"token": token, "revision": p.Revision + 1}, err
}
func (a *App) triggerHistory(r *request) (any, error) {
	var t autoTrigger
	if e := ownRules(r.DB, r.Actor).First(&t, r.ID()).Error; e != nil {
		return nil, e
	}
	rows := []eventReceipt{}
	if e := r.DB.Omit("Body", "Digest", "Chain", "EventKey").Where("trigger_id=?", t.ID).Order("id DESC").Limit(100).Find(&rows).Error; e != nil {
		return nil, e
	}
	return rows, nil
}
func (a *App) emitMessage(r *request) (any, error) {
	var p rules.Message
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.Validate(); e != nil {
		return nil, e
	}
	if !a.limiter.Take("event-user:"+r.Actor.Login, 100, time.Minute) {
		return nil, core.Fail(429, "请稍后再试")
	}
	var ids []int64
	e := r.manage(func(tx *gorm.DB) error {
		var e error
		if e := r.tokenFresh(tx, true); e != nil {
			return e
		}
		ids, e = emitPrivate(tx, r.Actor.ID, "business", rules.Event{Message: p}, nil)
		if e != nil {
			return e
		}
		if err := queueNotice(tx, r.Actor.ID, "business.event", 0, "received", p.EventID); err != nil {
			return err
		}
		return r.Audit(tx, "ai.trigger.emit", fmt.Sprintf("%d", len(ids)))
	})
	return obj{"receipts": ids}, e
}
func (a *App) receiveEvent(r *request) (any, error) {
	if !a.limiter.Take("event-ip:"+r.ClientIP(), 120, time.Minute) {
		return nil, core.Fail(429, "请稍后再试")
	}
	val, ok := strings.CutPrefix(r.GetHeader("Authorization"), "Bearer ")
	if !ok || len(val) < 26 || len(val) > 128 {
		return nil, core.Denied
	}
	var p rules.Message
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.Validate(); e != nil {
		return nil, e
	}
	var id int64
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		var t autoTrigger
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("enabled AND NOT archived").First(&t, r.ID()).Error; e != nil || t.SecretHash == "" || subtle.ConstantTimeCompare([]byte(t.SecretHash), []byte(tokenHash(val))) != 1 || !rules.External(t.Pattern) {
			return core.Denied
		}
		u, e := flowUser(tx, t.OwnerID, t.OwnerRevision)
		if e != nil || !u.Can("ai:trigger:hook") {
			return core.Denied
		}
		event := rules.Event{Message: p}
		if !t.Spec.Filter.Match(t.Pattern, event) {
			return nil
		}
		id, e = enqueueSignal(tx, t, "hook", event, nil)
		return e
	})
	return obj{"accepted": id != 0, "id": id}, e
}
