package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/recall"
	"zhiheng/internal/store"
)

type factCopy struct {
	FactID     int64 `gorm:"primaryKey;autoIncrement:false"`
	OwnerID    int64
	AgentID    int64
	SkillID    int64
	Backend    string
	Stamp      string
	Subject    string
	ExternalID string
	Tag        string
}

func (factCopy) TableName() string { return "ai_fact_copies" }
func (a *App) factIndex(alias, stamp string) recall.Index {
	if stamp == "" || a.backendStamp(alias) != stamp {
		return nil
	}
	b := a.Cfg.Services.MemoryBackends[alias]
	return recall.New(b.Endpoint, b.Key)
}
func (a *App) memoryTag(s factScope, id int64) string {
	h := hmac.New(sha256.New, []byte(a.Cfg.Key))
	fmt.Fprintf(h, "zh-fact-v1/%d/%d/%d/%d/%d", a.spaceID, s.OwnerID, s.AgentID, s.SkillID, id)
	return fmt.Sprintf("zh_%x", h.Sum(nil)[:20])
}
func (a *App) indexMatches(db *gorm.DB, u core.Actor, options factOptions, question string) map[int64]bool {
	index := a.factIndex(options.Backend, options.Stamp)
	s := options.Scope
	if index == nil || s.OwnerID != u.ID || options.ActorRevision != u.Revision || privatePref.MatchString(question) {
		return nil
	}
	var rows []factCopy
	subject := a.memoryTag(s, 0)
	if s.query(db).Where("subject=? AND backend=? AND stamp=?", subject, options.Backend, options.Stamp).Find(&rows).Error != nil || len(rows) == 0 || store.Fresh(db, u) != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(db.Statement.Context, 2500*time.Millisecond)
	defer cancel()
	matches, e := index.Search(ctx, subject, agent.Clip(question, 500))
	if e != nil {
		return nil
	}
	found := map[int64]bool{}
	for _, x := range matches {
		for _, row := range rows {
			if row.ExternalID == x.ID && row.Tag == x.Metadata.Tag && x.Score >= .25 {
				found[row.FactID] = true
			}
		}
	}
	return found
}

// Only locally recorded identifiers can be removed or recalled. A provider can
// rank local records but cannot contribute any text, identities or permissions.
func (a *App) reconcileFacts(db *gorm.DB, s factScope, save bool) (int, error) {
	ctx, cancel := context.WithTimeout(db.Statement.Context, 30*time.Second)
	defer cancel()
	db = db.WithContext(ctx)
	options, e := s.options(db)
	if e != nil {
		return 0, e
	}
	index := a.factIndex(options.Backend, options.Stamp)
	var u store.User
	if e = db.Where("id=?", s.OwnerID).Limit(1).Find(&u).Error; e != nil {
		return 0, e
	}
	if u.ID > 0 && u.Active && !u.MustChange {
		if e = access.Resolve(db, &u.Actor); e != nil {
			return 0, e
		}
	}
	allowed := index != nil && options.ActorRevision == u.Revision && u.Active && !u.MustChange
	if allowed {
		kind, err := a.noteRight(db, u.Actor, s.AgentID, s.SkillID)
		allowed = err == nil && kind == "chat"
	}
	var existing []factCopy
	if e = s.query(db).Find(&existing).Error; e != nil {
		return 0, e
	}
	valid := map[int64]factItem{}
	var rows []factItem
	if allowed {
		// External indexing never receives derived workflow or transcript text.
		if e = s.query(db).Where("state='active' AND confidence>=50 AND journal_id IS NULL AND source_id IS NULL").Order("id").Limit(128).Find(&rows).Error; e != nil {
			return 0, e
		}
		for _, v := range rows {
			if v.FactText.valid() {
				valid[v.ID] = v
			}
		}
	}
	count := 0
	subject := a.memoryTag(s, 0)
	for _, old := range existing {
		if valid[old.FactID].ID > 0 && old.Subject == subject && old.Backend == options.Backend && old.Stamp == options.Stamp {
			delete(valid, old.FactID)
			continue
		}
		client := a.factIndex(old.Backend, old.Stamp)
		if client == nil || client.Forget(ctx, old.Subject, old.Tag, old.ExternalID) != nil {
			return count, core.Fail(502, "原索引不可用，已停止引用。待恢复原服务后重试移除")
		}
		if e = db.Where("fact_id=? AND tag=?", old.FactID, old.Tag).Delete(&factCopy{}).Error; e != nil {
			return count, e
		}
		count++
	}
	if !save {
		return count, nil
	}
	if !allowed {
		return count, core.Bad("请先选择并确认可用的内网记忆服务")
	}
	for _, v := range rows {
		if valid[v.ID].ID == 0 {
			continue
		}
		current, e := s.options(db)
		if e != nil || current.Revision != options.Revision || store.Fresh(db, u.Actor) != nil {
			return count, core.Conflict
		}
		var live int64
		if e = db.Model(&factItem{}).Where("id=? AND revision=? AND state='active'", v.ID, v.Revision).Count(&live).Error; e != nil || live != 1 {
			return count, core.Conflict
		}
		tag := a.memoryTag(s, v.ID)
		x, err := index.Save(ctx, subject, tag, v.Label+"："+v.Body)
		if err != nil {
			return count, core.Fail(502, "内网记忆索引未确认写入，已保留本地记录")
		}
		row := factCopy{FactID: v.ID, OwnerID: s.OwnerID, AgentID: s.AgentID, SkillID: s.SkillID, Backend: options.Backend, Stamp: options.Stamp, Subject: subject, ExternalID: x, Tag: tag}
		if err = db.Create(&row).Error; err != nil {
			_ = index.Forget(ctx, subject, tag, x)
			return count, err
		}
		count++
	}
	return count, nil
}
func (a *App) syncFacts(r *request) (any, error) {
	s, e := a.factAccess(r.DB, r)
	if e != nil {
		return nil, e
	}
	var p struct {
		Consent bool `json:"consent"`
	}
	if e = r.BindJSON(&p); e != nil || !p.Consent {
		return nil, core.Denied
	}
	if !a.factSync.TryLock() {
		return nil, core.Conflict
	}
	defer a.factSync.Unlock()
	opt, e := s.options(r.DB)
	if e != nil {
		return nil, e
	}
	n, e := a.reconcileFacts(r.DB, s, opt.Backend != "")
	if err := r.Audit(r.DB, "ai.memory.sync", fmt.Sprintf("员工 #%d · %d · 成功=%t", s.AgentID, n, e == nil)); err != nil {
		return nil, err
	}
	return obj{"count": n}, e
}
func (a *App) factLoop(ctx context.Context) {
	tick := time.NewTicker(15 * time.Second)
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
		db := a.DB.WithContext(ctx)
		if err := a.reviewDay(db); err != nil && ctx.Err() == nil {
			slog.Warn("daily fact review incomplete")
		}
		if a.factSync.TryLock() {
			var rows []factScope
			if e := db.Raw(`SELECT DISTINCT c.owner_id,c.agent_id,c.skill_id FROM ai_fact_copies c
     LEFT JOIN ai_facts f ON f.id=c.fact_id LEFT JOIN ai_fact_options o ON o.owner_id=c.owner_id AND o.agent_id=c.agent_id AND o.skill_id=c.skill_id
     LEFT JOIN users u ON u.id=c.owner_id WHERE f.id IS NULL OR f.state<>'active' OR f.confidence<50 OR
      o.owner_id IS NULL OR o.backend<>c.backend OR o.stamp<>c.stamp OR u.revision<>o.actor_revision OR NOT u.active LIMIT 10`).Scan(&rows).Error; e == nil {
				for _, s := range rows {
					if _, e = a.reconcileFacts(db, s, false); e != nil && ctx.Err() == nil {
						slog.Warn("memory index removal pending")
					}
				}
			}
			a.factSync.Unlock()
		}
	}
}
