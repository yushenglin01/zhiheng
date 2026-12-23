package server

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
)

const evolveCode = "ai:agent:evolve"

type growthOptions struct {
	OwnerID       int64      `json:"-" gorm:"primaryKey;autoIncrement:false"`
	ActorRevision int64      `json:"-"`
	Revision      int64      `json:"revision"`
	Recall        bool       `json:"recall"`
	TeamRecall    bool       `json:"teamRecall"`
	Learn         bool       `json:"learn"`
	LearnSince    *time.Time `json:"learnSince,omitempty"`
	UpdatedAt     time.Time  `json:"-"`
}

func (growthOptions) TableName() string { return "ai_growth_options" }

type sharedNote struct {
	ID           int64      `json:"id"`
	OwnerID      int64      `json:"-"`
	Scope        string     `json:"scope"`
	TeamID       *int64     `json:"teamId,omitempty"`
	TeamRevision int64      `json:"teamRevision,omitempty"`
	Keyword      string     `json:"keyword"`
	Body         string     `json:"body"`
	Revision     int64      `json:"revision"`
	Recalls      int64      `json:"recalls"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	Editable     bool       `json:"editable" gorm:"-"`
}

func (sharedNote) TableName() string { return "ai_shared_notes" }

func (a *App) growthRoutes(g *gin.RouterGroup) {
	g.GET("/growth", a.wrap("ai:agent:memory|ai:agent:evolve", a.growthHub))
	g.POST("/growth/options", a.wrap("ai:agent:memory|ai:agent:evolve", a.growthSaveOptions))
	g.POST("/growth/notes", a.wrap("ai:agent:memory", a.writeSharedNote))
	g.POST("/growth/skills/:id", a.wrap(evolveCode, a.controlPersonalSkill))
}

func currentGrowth(db *gorm.DB, u core.Actor) (growthOptions, error) {
	var o growthOptions
	e := db.Where("owner_id=?", u.ID).Limit(1).Find(&o).Error
	if o.ActorRevision != u.Revision {
		o = growthOptions{Revision: o.Revision, ActorRevision: u.Revision, OwnerID: u.ID}
	}
	return o, e
}

func canReadTeamMemory(u core.Actor, t team) bool {
	return t.ID > 0 && !t.Archived && t.Config.Enabled && t.Config.allowed(u, "ai:team:view") && t.Config.allowed(u, "ai:team:run") && t.Config.allowed(u, memoryCode)
}
func canWriteNote(u core.Actor, n sharedNote, t team) bool {
	if !u.Can(memoryCode) {
		return false
	}
	switch n.Scope {
	case "personal":
		return n.OwnerID == u.ID && n.TeamID == nil
	case "global":
		return agentAllowed(u, 0, "ai:agent:global") && n.TeamID == nil
	case "team":
		return canReadTeamMemory(u, t) && t.ID == idValue(n.TeamID) && t.Config.allowed(u, "ai:team:memory")
	}
	return false
}
func roleNotes(db *gorm.DB, uid int64, ids []int64) *gorm.DB {
	q := db.Where("(expires_at IS NULL OR expires_at>now())")
	return q.Where("(scope='personal' AND owner_id=?) OR scope='global' OR (scope='team' AND team_id IN ?)", uid, ids)
}

func (a *App) growthHub(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	u := r.Actor
	o, e := currentGrowth(r.DB, u)
	if e != nil {
		return nil, e
	}
	teamMap := map[int64]team{}
	ids := []int64{}
	teams := []obj{}
	notes := []sharedNote{}
	if u.Can(memoryCode) {
		if u.Can("ai:team:view") {
			var all []team
			if e := formedTeams(r.DB).Where("NOT archived AND enabled").Order("id DESC").Find(&all).Error; e != nil {
				return nil, e
			}
			for _, t := range all {
				if canReadTeamMemory(u, t) {
					teamMap[t.ID] = t
					ids = append(ids, t.ID)
					teams = append(teams, obj{"id": t.ID, "revision": t.Revision, "name": t.Config.Name, "write": t.Config.allowed(u, "ai:team:memory")})
				}
			}
		}
		var rows []sharedNote
		if e := roleNotes(r.DB, u.ID, ids).Order("updated_at DESC,id DESC").Find(&rows).Error; e != nil {
			return nil, e
		}
		for _, n := range rows {
			t := teamMap[idValue(n.TeamID)]
			if n.Scope == "team" && (t.ID == 0 || n.TeamRevision != t.Revision) {
				continue
			}
			n.Editable = canWriteNote(u, n, t)
			notes = append(notes, n)
		}
	}
	skills, e := personalList(r.DB, u)
	if e != nil {
		return nil, e
	}
	return obj{"options": o, "notes": notes, "teams": teams, "skills": skills, "publish": agentAllowed(u, 0, "ai:agent:global"), "evolve": u.Can(evolveCode), "memory": u.Can(memoryCode)}, nil
}

func (a *App) growthSaveOptions(r *request) (any, error) {
	var p struct {
		Revision   int64 `json:"revision"`
		Recall     bool  `json:"recall"`
		TeamRecall bool  `json:"teamRecall"`
		Learn      bool  `json:"learn"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	u := r.Actor
	if r.Token != nil || p.Learn && !u.Can(evolveCode) || (p.Recall || p.TeamRecall) && !u.Can(memoryCode) || p.TeamRecall && !u.Can("ai:team:run") {
		return nil, core.Denied
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		o, e := currentGrowth(tx, u)
		if e != nil {
			return e
		}
		if o.Revision != p.Revision {
			return core.Conflict
		}
		if p.Learn && !o.Learn {
			now := time.Now()
			o.LearnSince = &now
		}
		if !p.Learn {
			o.LearnSince = nil
		}
		o.OwnerID = u.ID
		o.ActorRevision = u.Revision
		o.Recall = p.Recall
		o.TeamRecall = p.TeamRecall
		o.Learn = p.Learn
		o.Revision++
		if e := tx.Save(&o).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.growth.options", fmt.Sprintf("v%d · recall=%t team=%t learn=%t", o.Revision, o.Recall, o.TeamRecall, o.Learn))
	})
}

func (a *App) writeSharedNote(r *request) (any, error) {
	var p struct {
		reference
		Scope        string `json:"scope"`
		TeamID       int64  `json:"teamId"`
		TeamRevision int64  `json:"teamRevision"`
		Keyword      string `json:"keyword"`
		Body         string `json:"body"`
		Days         int    `json:"days"`
		Remove       bool   `json:"remove"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if r.Token != nil || !slices.Contains([]string{"global", "personal", "team"}, p.Scope) || (p.TeamID != 0) != (p.Scope == "team") || p.ID < 0 || p.ID == 0 && (p.Remove || p.Revision != 0) {
		return nil, core.Denied
	}
	p.Keyword = strings.TrimSpace(p.Keyword)
	p.Body = strings.TrimSpace(p.Body)
	if !p.Remove && (!core.Text(p.Body, 220) || p.Keyword != "" && !core.Text(p.Keyword, 40) || privatePref.MatchString(p.Body+" "+p.Keyword) || p.Days < 0 || p.Days > 365) {
		return nil, core.Bad("请填写单行非敏感内容，正文最多 220 字，关键词最多 40 字，有效期 0 至 365 天")
	}
	n := sharedNote{OwnerID: r.Actor.ID, Scope: p.Scope}
	e := r.manage(func(tx *gorm.DB) error {
		var t team
		if p.Scope == "team" {
			if e := formedTeams(tx).Where("id=?", p.TeamID).First(&t).Error; e != nil {
				return e
			}
			if t.Revision != p.TeamRevision {
				return core.Conflict
			}
			n.TeamID = &t.ID
			n.TeamRevision = t.Revision
		}
		if !canWriteNote(r.Actor, n, t) {
			return core.Denied
		}
		if p.ID > 0 {
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&n, p.ID).Error; e != nil {
				return e
			}
			if !canWriteNote(r.Actor, n, t) || n.Scope != p.Scope || n.TeamRevision != t.Revision {
				return core.Denied
			}
			if n.Revision != p.Revision {
				return core.Conflict
			}
		} else {
			q := tx.Model(&sharedNote{}).Where("scope=? AND (expires_at IS NULL OR expires_at>now())", n.Scope)
			if n.Scope == "team" {
				q = q.Where("team_id=? AND team_revision=?", t.ID, t.Revision)
			}
			if n.Scope == "personal" {
				q = q.Where("owner_id=?", n.OwnerID)
			}
			var count int64
			if e := q.Count(&count).Error; e != nil {
				return e
			}
			if count >= 40 {
				return core.Bad("当前范围已有 40 条长期记忆")
			}
		}
		if p.Remove {
			if e := tx.Delete(&n).Error; e != nil {
				return e
			}
			n.Body = ""
			n.Keyword = ""
			return r.Audit(tx, "ai.growth.remove", fmt.Sprintf("%s #%d", p.Scope, n.ID))
		}
		n.Revision++
		n.Keyword = p.Keyword
		n.Body = p.Body
		n.ExpiresAt = nil
		if p.Days > 0 {
			expires := time.Now().Add(time.Duration(p.Days) * 24 * time.Hour)
			n.ExpiresAt = &expires
		}
		if e := tx.Save(&n).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.growth.note", fmt.Sprintf("%s #%d v%d", p.Scope, n.ID, n.Revision))
	})
	return n, e
}
