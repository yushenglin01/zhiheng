package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/core"
)

type preferenceRef struct {
	reference
	LinkID int64 `json:"linkId,omitempty"`
}

func (a *App) linkedNotes(db *gorm.DB, u core.Actor, id, skill int64, ids []int64) ([]privateNote, error) {
	var rows []privateNote
	q := db.Table("ai_memories AS n").Select("n.*,l.id AS link_id").Joins("JOIN ai_memory_links l ON l.note_id=n.id AND l.revision=n.revision").Where("n.owner_id=? AND n.kind='preference' AND l.agent_id=? AND l.skill_id=? AND (n.expires_at IS NULL OR n.expires_at>now())", u.ID, id, skill)
	if len(ids) > 0 {
		q = q.Where("n.id IN ?", ids)
	}
	if e := q.Order("l.id DESC").Limit(40).Scan(&rows).Error; e != nil {
		return nil, e
	}
	out := []privateNote{}
	seen := map[[2]int64]bool{}
	for _, n := range rows {
		k := [2]int64{n.AgentID, n.SkillID}
		ok, have := seen[k]
		if !have {
			kind, e := a.noteRight(db, u, n.AgentID, n.SkillID)
			ok = e == nil && kind == "chat"
			seen[k] = ok
		}
		if ok {
			out = append(out, n)
		}
	}
	return out, nil
}
func (a *App) chatMemory(tx *gorm.DB, r *request, skill int64) (memorySettings, error) {
	s := memorySettings{OwnerID: r.Actor.ID, AgentID: r.ID(), SkillID: skill}
	kind, e := a.noteRight(tx, r.Actor, r.ID(), skill)
	if e != nil {
		return s, e
	}
	if kind != "chat" {
		return s, core.Bad("当前技能不支持对话偏好")
	}
	e = s.scope(tx).Limit(1).Find(&s).Error
	return s, e
}
func (a *App) memoryHub(r *request) (any, error) {
	id, _ := strconv.ParseInt(r.Query("skillId"), 10, 64)
	s, e := a.chatMemory(r.DB, r, id)
	if e != nil {
		return nil, e
	}
	list := []suggestion{}
	if e := s.scope(r.DB).Where("expires_at>now()").Order("score DESC,updated_at DESC").Limit(32).Find(&list).Error; e != nil {
		return nil, e
	}
	links := []memoryLink{}
	if e := r.DB.Table("ai_memory_links l").Select("l.*").Joins("JOIN ai_memories n ON n.id=l.note_id AND n.revision=l.revision").Where("n.owner_id=? AND n.agent_id=? AND n.skill_id=? AND (n.expires_at IS NULL OR n.expires_at>now())", r.Actor.ID, r.ID(), id).Order("l.id DESC").Scan(&links).Error; e != nil {
		return nil, e
	}
	return obj{"settings": s, "inbox": list, "links": links}, nil
}
func (a *App) configureMemory(r *request) (any, error) {
	var p struct {
		SkillID     int64 `json:"skillId"`
		Revision    int64 `json:"revision"`
		Enabled     bool  `json:"enabled"`
		Consolidate bool  `json:"consolidate"`
		Now         bool  `json:"now"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		s, e := a.chatMemory(tx, r, p.SkillID)
		if e != nil {
			return e
		}
		if p.Revision != s.Revision {
			return core.Conflict
		}
		was := s.Revision
		s.Enabled = p.Enabled
		s.Consolidate = p.Consolidate
		s.Revision++
		if was == 0 {
			e = tx.Create(&s).Error
		} else {
			res := s.scope(tx).Model(&memorySettings{}).Where("revision=?", was).Updates(obj{"revision": s.Revision, "enabled": s.Enabled, "consolidate": s.Consolidate})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return core.Conflict
			}
		}
		if e != nil {
			return e
		}
		for kind, erase := range map[string]bool{"preference": !s.Enabled, "summary": !s.Consolidate && !p.Now} {
			if erase {
				if e := s.scope(tx).Where("kind=?", kind).Delete(&suggestion{}).Error; e != nil {
					return e
				}
			}
		}
		if p.Now {
			if e := s.combine(tx); e != nil {
				return e
			}
		}
		return r.Audit(tx, "ai.memory.settings", fmt.Sprintf("#%d · #%d · %t/%t/%t", s.AgentID, s.SkillID, p.Enabled, p.Consolidate, p.Now))
	})
}
func (a *App) decideMemory(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Accept   bool   `json:"accept"`
		Body     string `json:"body"`
		Days     int    `json:"days"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var out privateNote
	e := r.manage(func(tx *gorm.DB) error {
		var item suggestion
		if e := tx.Where("owner_id=? AND expires_at>now()", r.Actor.ID).Clauses(clause.Locking{Strength: "UPDATE"}).First(&item, r.ID()).Error; e != nil {
			return e
		}
		if item.Revision != p.Revision {
			return core.Conflict
		}
		s := memorySettings{OwnerID: r.Actor.ID, AgentID: item.AgentID, SkillID: item.SkillID}
		kind, e := a.noteRight(tx, r.Actor, s.AgentID, s.SkillID)
		if e != nil {
			return e
		}
		if kind != "chat" {
			return core.Denied
		}
		if p.Accept {
			if !core.Text(p.Body, 240) || !slices.Contains([]int{7, 30, 90, 365}, p.Days) {
				return core.Bad("请核对单行偏好和期限")
			}
			if item.Kind == "summary" {
				var refs []preferenceRef
				if json.Unmarshal([]byte(item.Sources), &refs) != nil || len(refs) < 2 {
					return core.Conflict
				}
				if _, e := a.recall(tx, r.Actor, AgentRun{Kind: "chat", AgentID: item.AgentID, SkillID: item.SkillID, UserID: r.Actor.ID, MemoryRefs: item.Sources, MemoryCount: len(refs)}); e != nil {
					return e
				}
			}
			exp := time.Now().AddDate(0, 0, p.Days)
			out = privateNote{OwnerID: r.Actor.ID, AgentID: s.AgentID, SkillID: s.SkillID, Body: p.Body, Kind: "preference", Revision: 1, ExpiresAt: &exp}
			if e := s.insertNote(tx, &out); e != nil {
				return e
			}
		}
		if e := tx.Delete(&item).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.memory.decide", fmt.Sprintf("#%d · %t", item.ID, p.Accept))
	})
	return obj{"id": out.ID}, e
}
func (s memorySettings) insertNote(tx *gorm.DB, n *privateNote) error {
	var count int64
	if e := noteScope(tx, s.OwnerID, s.AgentID, s.SkillID).Model(&privateNote{}).Count(&count).Error; e != nil {
		return e
	}
	if count >= 40 {
		return core.Bad("每个员工技能最多保留 40 条")
	}
	var same int64
	if e := noteScope(tx, s.OwnerID, s.AgentID, s.SkillID).Model(&privateNote{}).Where("kind=? AND body=?", n.Kind, n.Body).Count(&same).Error; e != nil {
		return e
	}
	if same != 0 {
		return core.Bad("已有相同内容，请删除重复项")
	}
	return tx.Create(n).Error
}
func (a *App) linkMemory(r *request) (any, error) {
	var p struct {
		Revision int64 `json:"revision"`
		AgentID  int64 `json:"agentId"`
		SkillID  int64 `json:"skillId"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	link := memoryLink{AgentID: p.AgentID, SkillID: p.SkillID, NoteID: r.ID(), Revision: p.Revision}
	e := r.manage(func(tx *gorm.DB) error {
		var n privateNote
		if e := tx.Where("owner_id=? AND kind='preference' AND (expires_at IS NULL OR expires_at>now())", r.Actor.ID).First(&n, r.ID()).Error; e != nil {
			return e
		}
		if p.Revision != n.Revision {
			return core.Conflict
		}
		if n.AgentID == p.AgentID && n.SkillID == p.SkillID {
			return core.Bad("请选择不同员工或技能")
		}
		for _, k := range [][2]int64{{n.AgentID, n.SkillID}, {p.AgentID, p.SkillID}} {
			kind, e := a.noteRight(tx, r.Actor, k[0], k[1])
			if e != nil {
				return e
			}
			if kind != "chat" {
				return core.Denied
			}
		}
		var count int64
		if e := tx.Table("ai_memory_links l").Joins("JOIN ai_memories n ON n.id=l.note_id").Where("l.agent_id=? AND l.skill_id=? AND n.owner_id=?", p.AgentID, p.SkillID, r.Actor.ID).Count(&count).Error; e != nil {
			return e
		}
		if count >= 40 {
			return core.Bad("目标员工已关联 40 条偏好")
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&link)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "ai.memory.share", fmt.Sprintf("#%d → #%d · #%d", n.ID, p.AgentID, p.SkillID))
	})
	return link, e
}
func (a *App) unlinkMemory(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		res := tx.Where("id=? AND revision=? AND note_id IN (SELECT id FROM ai_memories WHERE owner_id=?)", r.ID(), rev, r.Actor.ID).Delete(&memoryLink{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return core.Conflict
		}
		return r.Audit(tx, "ai.memory.unshare", fmt.Sprint(r.ID()))
	})
}

type archiveNote struct {
	Body      string     `json:"body"`
	Kind      string     `json:"kind"`
	Pinned    bool       `json:"pinned"`
	ExpiresAt *time.Time `json:"expiresAt,omitempty"`
}

func (a *App) archiveMemory(r *request) (any, error) {
	var p struct {
		SkillID int64         `json:"skillId"`
		Format  string        `json:"format"`
		Items   []archiveNote `json:"items"`
		Confirm bool          `json:"confirm"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Format != "zhiheng.preferences.v1" || !p.Confirm || len(p.Items) < 1 || len(p.Items) > 40 {
		return nil, core.Bad("请确认导入有效的个人记忆文件")
	}
	return obj{"count": len(p.Items)}, r.manage(func(tx *gorm.DB) error {
		s, e := a.chatMemory(tx, r, p.SkillID)
		if e != nil {
			return e
		}
		for _, v := range p.Items {
			if !slices.Contains([]string{"question", "preference"}, v.Kind) || !core.Text(v.Body, 500) || strings.TrimSpace(v.Body) != v.Body || v.Kind == "preference" && !core.Text(v.Body, 240) || v.ExpiresAt != nil && (!v.ExpiresAt.After(time.Now()) || v.ExpiresAt.After(time.Now().AddDate(1, 0, 1))) {
				return core.Bad("文件中有过期、超长或无效偏好，未写入任何记录")
			}
			row := privateNote{OwnerID: s.OwnerID, AgentID: s.AgentID, SkillID: s.SkillID, Kind: v.Kind, Body: v.Body, Revision: 1, ExpiresAt: v.ExpiresAt, Pinned: v.Pinned}
			if e := s.insertNote(tx, &row); e != nil {
				return e
			}
		}
		return r.Audit(tx, "ai.memory.import", fmt.Sprintf("#%d · %d", s.AgentID, len(p.Items)))
	})
}
