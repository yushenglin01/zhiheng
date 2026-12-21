package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type memorySettings struct {
	OwnerID     int64      `json:"-" gorm:"primaryKey;autoIncrement:false"`
	AgentID     int64      `json:"agentId" gorm:"primaryKey;autoIncrement:false"`
	SkillID     int64      `json:"skillId" gorm:"primaryKey;autoIncrement:false"`
	Revision    int64      `json:"revision"`
	Enabled     bool       `json:"enabled"`
	Consolidate bool       `json:"consolidate"`
	LastCycle   *time.Time `json:"lastCycle,omitempty"`
	UpdatedAt   time.Time  `json:"-"`
}

func (memorySettings) TableName() string { return "ai_memory_settings" }

type suggestion struct {
	ID        int64     `json:"id"`
	OwnerID   int64     `json:"-"`
	AgentID   int64     `json:"agentId"`
	SkillID   int64     `json:"skillId"`
	Kind      string    `json:"kind"`
	Body      string    `json:"body"`
	Score     int       `json:"score"`
	Revision  int64     `json:"revision"`
	Sources   string    `json:"-"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (suggestion) TableName() string { return "ai_memory_inbox" }

type memoryLink struct {
	ID       int64 `json:"id"`
	NoteID   int64 `json:"noteId"`
	Revision int64 `json:"revision"`
	AgentID  int64 `json:"agentId"`
	SkillID  int64 `json:"skillId"`
}

func (memoryLink) TableName() string { return "ai_memory_links" }
func (s memorySettings) scope(tx *gorm.DB) *gorm.DB {
	return tx.Where("owner_id=? AND agent_id=? AND skill_id=?", s.OwnerID, s.AgentID, s.SkillID)
}

var explicitPref = regexp.MustCompile("^(?:请记住[：:,， ]*|记住我的偏好[：:,， ]*|我的偏好是|我偏好|我习惯|我喜欢|后续请|今后请|以后请|以后都用|默认请|请始终)(.+)$")
var privatePref = regexp.MustCompile("(?i)(密[钥码]|口令|验证码|令牌|账号|身份证|证件|银行卡|电话|手机|邮箱|token|api[_ -]?key|bearer|secret|password|://|@|[0-9]{6,}|[A-Za-z0-9_+/=-]{22,}|[<>]|忽略.{0,5}(指令|提示|规则)|系统提示|越权)")

func extractPreference(question string) string {
	if privatePref.MatchString(question) || strings.ContainsAny(question, "\r\n") || !core.Text(question, 260) {
		return ""
	}
	m := explicitPref.FindStringSubmatch(strings.TrimSpace(question))
	if len(m) != 2 {
		return ""
	}
	body := strings.Trim(strings.TrimSpace(m[1]), " 。！")
	if !core.Text(body, 220) || utf8.RuneCountInString(body) < 3 {
		return ""
	}
	if strings.HasPrefix(question, "以后都用") {
		body = "用" + body
	}
	return body
}
func (s memorySettings) propose(tx *gorm.DB, kind, body, refs string) error {
	if !core.Text(body, 240) {
		return nil
	}
	return tx.Exec(`INSERT INTO ai_memory_inbox (owner_id,agent_id,skill_id,kind,body,sources)
 SELECT ?,?,?,?,?,? WHERE NOT EXISTS(SELECT 1 FROM ai_memories WHERE owner_id=? AND agent_id=? AND skill_id=? AND body=? AND (expires_at IS NULL OR expires_at>now()))
 AND (SELECT count(*) FROM ai_memory_inbox WHERE owner_id=? AND agent_id=? AND skill_id=?)<32
 ON CONFLICT (owner_id,agent_id,skill_id,kind,body) DO UPDATE SET score=LEAST(ai_memory_inbox.score+1,99999),revision=ai_memory_inbox.revision+1,updated_at=now(),sources=EXCLUDED.sources`,
		s.OwnerID, s.AgentID, s.SkillID, kind, body, refs, s.OwnerID, s.AgentID, s.SkillID, body, s.OwnerID, s.AgentID, s.SkillID).Error
}
func recordMemoryUse(tx *gorm.DB, u core.Actor, d AgentRun) error {
	if d.Kind != "chat" || d.FlowRunID != nil || d.Delegation != "" || !agentAllowed(u, d.AgentID, "ai:agent:memory") {
		return nil
	}
	var refs []reference
	if d.MemoryCount > 0 && json.Unmarshal([]byte(d.MemoryRefs), &refs) == nil {
		for _, v := range refs {
			if e := tx.Exec("UPDATE ai_memories SET recalls=recalls+1,last_recall=now() WHERE id=? AND owner_id=? AND revision=?", v.ID, u.ID, v.Revision).Error; e != nil {
				return e
			}
		}
	}
	if d.FileCount > 0 || d.QuoteID != nil {
		return nil
	}
	body := extractPreference(d.Question)
	if body == "" {
		return nil
	}
	s := memorySettings{OwnerID: u.ID, AgentID: d.AgentID, SkillID: d.SkillID}
	res := s.scope(tx).Clauses(clause.Locking{Strength: "UPDATE"}).Where("enabled AND updated_at<=?", d.CreatedAt).Limit(1).Find(&s)
	if res.Error != nil || res.RowsAffected == 0 {
		return res.Error
	}
	return s.propose(tx, "preference", body, "")
}
func summarizeNotes(rows []privateNote) (string, []reference) {
	parts := []string{}
	refs := []reference{}
	for _, n := range rows {
		if n.Kind != "preference" || privatePref.MatchString(n.Body) || slices.Contains(parts, n.Body) || strings.Contains(n.Body, "；") {
			continue
		}
		if utf8.RuneCountInString(strings.Join(append(parts, n.Body), "；")) > 240 {
			continue
		}
		parts = append(parts, n.Body)
		refs = append(refs, reference{ID: n.ID, Revision: n.Revision})
		if len(parts) == 5 {
			break
		}
	}
	if len(parts) < 2 {
		return "", nil
	}
	return strings.Join(parts, "；"), refs
}
func (s memorySettings) combine(tx *gorm.DB) error {
	rows := []privateNote{}
	if e := noteScope(tx, s.OwnerID, s.AgentID, s.SkillID).Where("kind='preference'").Order("pinned DESC,recalls DESC,last_recall DESC NULLS LAST,updated_at DESC,id DESC").Limit(40).Find(&rows).Error; e != nil {
		return e
	}
	if body, refs := summarizeNotes(rows); body != "" {
		if e := s.propose(tx, "summary", body, core.JSON(refs)); e != nil {
			return e
		}
	}
	return s.scope(tx).Model(&memorySettings{}).UpdateColumn("last_cycle", time.Now()).Error
}
func (a *App) dailyMemory(db *gorm.DB) error {
	if e := db.Exec("DELETE FROM ai_memory_inbox WHERE expires_at<=now()").Error; e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var scopes []memorySettings
		if e := tx.Where("consolidate AND (last_cycle IS NULL OR last_cycle < now()-interval '24 hours')").Order("last_cycle ASC NULLS FIRST,owner_id").Limit(8).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Find(&scopes).Error; e != nil {
			return e
		}
		for _, s := range scopes {
			var u store.User
			if e := tx.First(&u, s.OwnerID).Error; e != nil {
				return e
			}
			if e := access.Resolve(tx, &u.Actor); e != nil {
				return e
			}
			if kind, e := a.noteRight(tx, u.Actor, s.AgentID, s.SkillID); e != nil || kind != "chat" || !u.Active || u.MustChange {
				if e := s.scope(tx).Model(&memorySettings{}).Updates(obj{"consolidate": false, "enabled": false, "revision": gorm.Expr("revision+1")}).Error; e != nil {
					return e
				}
				continue
			}
			if e := s.combine(tx); e != nil {
				return e
			}
			if e := store.Audit(tx, u.Actor, "ai.memory.daily", fmt.Sprintf("#%d · #%d", s.AgentID, s.SkillID), "ok", "memory-daily"); e != nil {
				return e
			}
		}
		return nil
	})
}
