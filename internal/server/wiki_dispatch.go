package server

import (
	"context"
	"crypto/sha256"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"sort"
	"time"
	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/wiki"
)

type wikiDispatch struct {
	ID            int64     `json:"id"`
	BookID        int64     `json:"bookId"`
	BookRevision  int64     `json:"revision"`
	OwnerID       int64     `json:"ownerId"`
	OwnerRevision int64     `json:"-"`
	Base          string    `json:"base"`
	PageKey       string    `json:"key"`
	TargetStamp   string    `json:"-"`
	Digest        string    `json:"digest"`
	Status        string    `json:"status"`
	Reviewer      *int64    `json:"reviewer,omitempty"`
	Mode          string    `json:"mode"`
	RemoteID      string    `json:"remoteId,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (wikiDispatch) TableName() string { return "wiki_dispatches" }
func (a *App) canWriteBase(u core.Actor, base string) bool {
	if u.Access == nil || !u.Can("ai:library:push") || u.Access.Limits.Documents != nil || a.Cfg.Services.Knowledge.Scopes[u.Dept+"/"+u.Role].Write[base] == "" {
		return false
	}
	for _, g := range u.Access.Grants {
		if g.Has("ai:library:push") && g.Has("ai:library:curate") && g.Has("knowledge:document:search") && g.Documents == nil && g.Allows(u.Role) && (g.Scope == "department" || g.Scope == "all") {
			return true
		}
	}
	return false
}
func (a *App) wikiTargets(u core.Actor) []string {
	keys := []string{}
	for base := range a.Cfg.Services.Knowledge.Scopes[u.Dept+"/"+u.Role].Write {
		if a.canWriteBase(u, base) {
			keys = append(keys, base)
		}
	}
	sort.Strings(keys)
	return keys
}

type dispatchPayload struct {
	Title   string     `json:"title"`
	Content string     `json:"content"`
	Sender  core.Actor `json:"-"`
}

func (a *App) checkDispatch(tx *gorm.DB, u core.Actor, d *wikiDispatch, initial bool) (dispatchPayload, error) {
	var out dispatchPayload
	var owner store.User
	if e := tx.First(&owner, d.OwnerID).Error; e != nil {
		return out, e
	}
	if e := access.Resolve(tx, &owner.Actor); e != nil {
		return out, e
	}
	if owner.Revision != d.OwnerRevision || !a.canWriteBase(owner.Actor, d.Base) {
		return out, core.Denied
	}
	owner.Action = "ai:library:push"
	var b wikiBook
	if e := tx.Where("owner_id=? AND revision=?", d.OwnerID, d.BookRevision).First(&b, d.BookID).Error; e != nil {
		if e == gorm.ErrRecordNotFound {
			return out, core.Conflict
		}
		return out, e
	}
	docs, e := briefDocuments(tx, owner.Actor, b.Materials, true, true)
	if e != nil {
		return out, e
	}
	if u.ID != d.OwnerID {
		if !u.Can("ai:library:approve") || (!u.Admin() && u.Dept != owner.Dept) {
			return out, core.Denied
		}
		u.Action = "ai:library:approve"
		if _, e := briefDocuments(tx, u, b.Materials, true, false); e != nil {
			return out, e
		}
	} else if !u.Can("ai:library:push") {
		return out, core.Denied
	}
	level := core.Grant{Clearance: owner.Role}
	for _, v := range docs {
		if v.Dept != "*" && v.Dept != owner.Dept || !level.Allows(v.Level) {
			return out, core.Denied
		}
	}
	p, ok := wiki.Build(docs, b.Focus, nil).Find(d.PageKey)
	if !ok || len(p.Evidence) == 0 {
		return out, core.Bad("请选择有出处的页面")
	}
	out.Title = agent.Clip(b.Title+" · "+p.Title, 100)
	out.Content = p.Markdown(docs)
	out.Sender = owner.Actor
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(core.JSON([]string{out.Title, out.Content}))))
	target := fmt.Sprintf("%x", sha256.Sum256([]byte(core.JSON([]string{a.Cfg.Services.Knowledge.Endpoint, owner.Dept, owner.Role, d.Base}))))
	if initial {
		d.Digest = digest
		d.TargetStamp = target
	} else if d.Digest != digest || d.TargetStamp != target {
		return dispatchPayload{}, core.Conflict
	}
	return out, nil
}
func (a *App) wikiDispatch(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Base     string `json:"base"`
		Key      string `json:"key"`
		Mode     string `json:"mode"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Key, 128) || p.Mode != "draft" && p.Mode != "publish" {
		return nil, core.Bad("请选择写回页面与目标状态")
	}
	d := wikiDispatch{BookID: r.ID(), BookRevision: p.Revision, PageKey: p.Key, Mode: p.Mode, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, Base: p.Base, Status: "pending"}
	e := r.manage(func(tx *gorm.DB) error {
		if _, e := a.checkDispatch(tx, r.Actor, &d, true); e != nil {
			return e
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&d)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Fail(409, "相同内容已申请或送出，请先核对回执")
		}
		return r.Audit(tx, "wiki.request", fmt.Sprint(d.ID))
	})
	return d, e
}
func (a *App) wikiOutbox(r *request) (any, error) {
	list := []wikiDispatch{}
	q := r.DB.Where("owner_id=?", r.Actor.ID)
	if r.Query("review") == "1" {
		if !r.Actor.Can("ai:library:approve") {
			return nil, core.Denied
		}
		q = r.DB.Where("owner_id<>? AND status='pending'", r.Actor.ID)
		if !r.Actor.Admin() {
			q = q.Where("owner_id IN (SELECT id FROM users WHERE dept=?)", r.Actor.Dept)
		}
	}
	if e := q.Order("id DESC").Limit(100).Find(&list).Error; e != nil {
		return nil, e
	}
	// Exclude proposals outside the reviewer's document scope before returning any metadata.
	if r.Query("review") == "1" {
		safe := []wikiDispatch{}
		for _, d := range list {
			if _, e := a.checkDispatch(r.DB, r.Actor, &d, false); e == nil {
				safe = append(safe, d)
			}
		}
		list = safe
	}
	return list, nil
}
func (a *App) wikiPayload(r *request) (any, error) {
	var d wikiDispatch
	if e := r.DB.First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	if d.Status != "pending" && r.Actor.ID != d.OwnerID {
		return nil, core.Denied
	}
	out, e := a.checkDispatch(r.DB, r.Actor, &d, false)
	if e != nil {
		return nil, e
	}
	if e := store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	return obj{"request": d, "payload": out}, nil
}
func (a *App) wikiDecision(r *request) (any, error) {
	var p struct {
		Decision string `json:"decision"`
		Digest   string `json:"digest"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var d wikiDispatch
	var out dispatchPayload
	e := r.manage(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, r.ID()).Error; e != nil {
			return e
		}
		if d.Status != "pending" || d.Digest != p.Digest || time.Since(d.CreatedAt) > 24*time.Hour {
			return core.Conflict
		}
		if p.Decision == "cancel" {
			if d.OwnerID != r.Actor.ID {
				return core.Denied
			}
			d.Status = "cancelled"
		} else {
			if d.OwnerID == r.Actor.ID || !r.Actor.Can("ai:library:approve") {
				return core.Denied
			}
			var e error
			out, e = a.checkDispatch(tx, r.Actor, &d, false)
			if e != nil {
				return e
			}
			d.Reviewer = &r.Actor.ID
			switch p.Decision {
			case "reject":
				d.Status = "rejected"
			case "approve":
				d.Status = "sending"
			default:
				return core.Bad("请选择审批结果")
			}
		}
		if e := tx.Save(&d).Error; e != nil {
			return e
		}
		return r.Audit(tx, "wiki."+p.Decision, fmt.Sprint(d.ID))
	})
	if e != nil || d.Status != "sending" {
		return d, e
	}
	// Reserve durably before a single outbound call. Cancellation or process
	// loss after dispatch cannot establish whether a remote write took place.
	ctx, cancel := context.WithTimeout(r.Ctx(), 18*time.Second)
	defer cancel()
	remote, dispatchErr := agent.SendKnowledge(ctx, a.Cfg.Services, out.Sender, d.Base, out.Title, out.Content, d.Mode)
	d.Status = "sent"
	d.RemoteID = remote
	if dispatchErr != nil {
		d.Status = "uncertain"
	}
	save, stop := context.WithTimeout(context.Background(), 4*time.Second)
	defer stop()
	e = a.DB.WithContext(save).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&wikiDispatch{}).Where("id=? AND status='sending'", d.ID).Updates(obj{"status": d.Status, "remote_id": remote})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "wiki."+d.Status, fmt.Sprint(d.ID))
	})
	return d, e
}
