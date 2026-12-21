package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
)

type privateNote struct {
	LinkID     int64      `json:"linkId,omitempty" gorm:"->;-:migration"`
	Recalls    int64      `json:"recalls,omitempty"`
	LastRecall *time.Time `json:"lastRecall,omitempty"`
	ID         int64      `json:"id"`
	OwnerID    int64      `json:"-"`
	AgentID    int64      `json:"agentId"`
	SkillID    int64      `json:"skillId"`
	Kind       string     `json:"kind"`
	Body       string     `json:"body"`
	Revision   int64      `json:"revision"`
	Pinned     bool       `json:"pinned"`
	ExpiresAt  *time.Time `json:"expiresAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

func (privateNote) TableName() string { return "ai_memories" }

type reference struct {
	ID       int64 `json:"id"`
	Revision int64 `json:"revision"`
}

func (a *App) noteRight(db *gorm.DB, u core.Actor, id, skillID int64) (string, error) {
	if skillID < 1 || !agentAllowed(u, id, "ai:agent:memory") {
		return "", core.Denied
	}
	c, _, e := a.resolveEmployee(db, u, id, skillID)
	if e != nil {
		return "", e
	}
	return c.Skill.Kind, nil
}
func noteScope(db *gorm.DB, uid, id, skill int64) *gorm.DB {
	return db.Where("owner_id=? AND agent_id=? AND skill_id=? AND (expires_at IS NULL OR expires_at>now())", uid, id, skill)
}
func (a *App) memories(r *request) (any, error) {
	skillID, e := strconv.ParseInt(r.Query("skillId"), 10, 64)
	if e != nil {
		return nil, core.Bad("请选择技能")
	}
	if _, e := a.noteRight(r.DB, r.Actor, r.ID(), skillID); e != nil {
		return nil, e
	}
	rows := []privateNote{}
	e = noteScope(r.DB, r.Actor.ID, r.ID(), skillID).Order("pinned desc,updated_at desc").Limit(40).Find(&rows).Error
	if e != nil {
		return nil, e
	}
	incoming, e := a.linkedNotes(r.DB, r.Actor, r.ID(), skillID, nil)
	return append(rows, incoming...), e
}
func (a *App) saveMemory(r *request) (any, error) {
	var p struct {
		reference
		SkillID int64  `json:"skillId"`
		Body    string `json:"body"`
		Kind    string `json:"kind"`
		Pinned  bool   `json:"pinned"`
		Days    int    `json:"days"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.ID < 0 || p.ID == 0 && (p.Revision != 0 || p.Days == -1) || !slices.Contains([]int{-1, 0, 7, 30, 90, 365}, p.Days) ||
		!slices.Contains([]string{"question", "preference"}, p.Kind) || !core.Text(p.Body, 500) || p.Kind == "preference" && !core.Text(p.Body, 240) {
		return nil, core.Bad("请检查分类、内容和有效期，常用问题最多 500 字，偏好最多 240 字")
	}
	var v privateNote
	err := r.manage(func(tx *gorm.DB) error {
		kind, e := a.noteRight(tx, r.Actor, r.ID(), p.SkillID)
		if e != nil {
			return e
		}
		if p.Kind == "preference" && kind != "chat" {
			return core.Bad("仅文本对话可使用偏好记忆")
		}
		if p.ID == 0 {
			var n int64
			if e := noteScope(tx, r.Actor.ID, r.ID(), p.SkillID).Model(&v).Count(&n).Error; e != nil {
				return e
			}
			if n >= 40 {
				return core.Bad("每个员工技能最多保留 40 条，请先清理旧记录")
			}
			v = privateNote{OwnerID: r.Actor.ID, AgentID: r.ID(), SkillID: p.SkillID, Kind: p.Kind}
		} else {
			if e := noteScope(tx, r.Actor.ID, r.ID(), p.SkillID).Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, p.ID).Error; e != nil {
				return e
			}
			if v.Revision != p.Revision || v.Kind != p.Kind {
				return core.Conflict
			}
		}
		v.Body = p.Body
		v.Pinned = p.Pinned
		v.Revision++
		if p.Days == 0 {
			v.ExpiresAt = nil
		}
		if p.Days > 0 {
			expires := time.Now().AddDate(0, 0, p.Days)
			v.ExpiresAt = &expires
		}
		if e := tx.Clauses(clause.Returning{}).Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.memory.save", fmt.Sprintf("#%d · %s · v%d", v.ID, v.Kind, v.Revision))
	})
	return v, err
}
func (a *App) deleteMemory(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, revision int64) error {
		var v privateNote
		if e := tx.Where("owner_id=?", r.Actor.ID).First(&v, r.ID()).Error; e != nil {
			return e
		}
		if revision != v.Revision {
			return core.Conflict
		}
		if e := tx.Delete(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.memory.delete", fmt.Sprint(v.ID))
	})
}

// Preferences must be explicitly selected for interactive text chat. A run
// pins the IDs and revisions, never a second copy of these private inputs.
func (a *App) recall(db *gorm.DB, u core.Actor, d AgentRun) ([]string, error) {
	if d.MemoryRefs == "" && d.MemoryCount == 0 {
		return nil, nil
	}
	if d.FlowRunID != nil || d.Delegation != "" || d.Kind != "chat" || d.UserID != u.ID || !agentAllowed(u, d.AgentID, "ai:agent:memory") {
		return nil, core.Denied
	}
	var refs []preferenceRef
	if json.Unmarshal([]byte(d.MemoryRefs), &refs) != nil || len(refs) < 1 || len(refs) > 6 || len(refs) != d.MemoryCount {
		return nil, core.Bad("每次最多选择 6 条偏好记忆")
	}
	ids := make([]int64, 0, len(refs))
	for _, v := range refs {
		if v.ID <= 0 || v.Revision <= 0 || slices.Contains(ids, v.ID) {
			return nil, core.Bad("偏好编号无效或重复")
		}
		ids = append(ids, v.ID)
	}
	var rows []privateNote
	if e := noteScope(db, u.ID, d.AgentID, d.SkillID).Where("kind='preference' AND id IN ?", ids).Find(&rows).Error; e != nil {
		return nil, e
	}
	if len(rows) != len(ids) {
		linked, e := a.linkedNotes(db, u, d.AgentID, d.SkillID, ids)
		if e != nil {
			return nil, e
		}
		rows = append(rows, linked...)
	}
	out := []string{}
	for _, ref := range refs {
		for _, row := range rows {
			if row.LinkID == ref.LinkID && row.ID == ref.ID && row.Revision == ref.Revision {
				out = append(out, row.Body)
				break
			}
		}
	}
	if len(out) != len(refs) {
		return nil, core.Fail(409, "偏好已更改、删除或到期，请重新选择并开启新对话")
	}
	return out, nil
}
