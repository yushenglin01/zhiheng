package server

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"zhiheng/internal/core"
	"zhiheng/internal/localindex"
	"zhiheng/internal/store"
)

const memoryCode = "ai:agent:memory"

type factScope struct {
	OwnerID int64 `json:"-" gorm:"primaryKey;autoIncrement:false"`
	AgentID int64 `json:"agentId" gorm:"primaryKey;autoIncrement:false"`
	SkillID int64 `json:"skillId" gorm:"primaryKey;autoIncrement:false"`
}

func (s factScope) query(db *gorm.DB) *gorm.DB {
	return db.Where("owner_id=? AND agent_id=? AND skill_id=?", s.OwnerID, s.AgentID, s.SkillID)
}

type factOptions struct {
	Scope         factScope  `json:"-" gorm:"embedded"`
	Revision      int64      `json:"revision"`
	ActorRevision int64      `json:"-"`
	Recall        bool       `json:"recall"`
	Daily         bool       `json:"daily"`
	Backend       string     `json:"backend"`
	Stamp         string     `json:"-"`
	NextReview    *time.Time `json:"nextReview,omitempty"`
	LastReview    *time.Time `json:"lastReview,omitempty"`
	Result        string     `json:"result,omitempty"`
	UpdatedAt     time.Time  `json:"-"`
}

func (factOptions) TableName() string { return "ai_fact_options" }

type FactText struct {
	Layer   string `json:"layer"`
	File    string `json:"file"`
	Section string `json:"section"`
	Label   string `json:"label"`
	Body    string `json:"body"`
}

func (v FactText) key() string { return core.JSON([]string{v.Layer, v.File, v.Section, v.Label}) }
func (v FactText) valid() bool {
	if !slices.Contains([]string{"profile", "fact", "daily", "workflow"}, v.Layer) {
		return false
	}
	for _, x := range []string{v.File, v.Section, v.Label} {
		if !core.Text(x, 36) || x != strings.TrimSpace(x) || strings.ContainsAny(x, "/\\:") || x == "." || x == ".." || privatePref.MatchString(x) {
			return false
		}
	}
	return core.Text(v.Body, 180) && strings.TrimSpace(v.Body) == v.Body && !privatePref.MatchString(v.Body)
}

type factItem struct {
	ID            int64 `json:"id"`
	OwnerID       int64 `json:"-"`
	AgentID       int64 `json:"agentId"`
	SkillID       int64 `json:"skillId"`
	FactText      `gorm:"embedded"`
	State         string    `json:"state"`
	Revision      int64     `json:"revision"`
	Confidence    int       `json:"confidence"`
	PriorID       int64     `json:"priorId"`
	PriorRevision int64     `json:"priorRevision"`
	SourceID      *int64    `json:"sourceId,omitempty"`
	JournalID     *int64    `json:"journalId,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (factItem) TableName() string { return "ai_facts" }
func (s factScope) options(db *gorm.DB) (factOptions, error) {
	var rows []factOptions
	e := s.query(db).Limit(1).Find(&rows).Error
	if len(rows) > 0 {
		return rows[0], e
	}
	return factOptions{Scope: s}, e
}
func (a *App) factRoutes(g *gin.RouterGroup) {
	const path = "/agents/:id/facts"
	g.GET(path, a.wrap(memoryCode, a.factList))
	g.PUT(path+"/settings", a.wrap(memoryCode, a.configureFacts))
	g.POST(path, a.wrap(memoryCode, a.changeFact))
	g.POST(path+"/extract", a.wrap(memoryCode, a.extractFacts))
	g.POST(path+"/sync", a.wrap(memoryCode, a.syncFacts))
	g.GET(path+"/archive", a.wrap(memoryCode, a.downloadFacts))
	g.POST(path+"/archive", a.wrap(memoryCode, a.importFacts))
	g.POST(path+"/workflow", a.wrap(memoryCode, a.previewJournal))
}
func (a *App) factAccess(db *gorm.DB, r *request) (factScope, error) {
	id, _ := strconv.ParseInt(r.Query("skillId"), 10, 64)
	s := factScope{r.Actor.ID, r.ID(), id}
	if r.Token != nil || id <= 0 {
		return s, core.Denied
	}
	k, e := a.noteRight(db, r.Actor, s.AgentID, id)
	if e != nil {
		return s, e
	}
	if k != "chat" {
		return s, core.Denied
	}
	return s, nil
}
func (a *App) factList(r *request) (any, error) {
	s, e := a.factAccess(r.DB, r)
	if e != nil {
		return nil, e
	}
	opts, e := s.options(r.DB)
	if e != nil {
		return nil, e
	}
	var rows []factItem
	if e = s.query(r.DB).Where("state IN ('active','proposed')").Order("updated_at DESC,id DESC").Limit(256).Find(&rows).Error; e != nil {
		return nil, e
	}
	visible := []factItem{}
	blocked := []reference{}
	for _, row := range rows {
		if a.factSource(r.DB, r.Actor, row) != nil {
			blocked = append(blocked, reference{row.ID, row.Revision})
			continue
		}
		visible = append(visible, row)
	}
	used := 0
	if e = s.query(r.DB).Table("ai_fact_copies").Select("count(*)").Scan(&used).Error; e != nil {
		return nil, e
	}
	ready := opts.Revision == 0 || opts.ActorRevision == r.Actor.Revision && (opts.Backend == "" || a.backendStamp(opts.Backend) == opts.Stamp)
	return obj{"items": visible, "unavailable": blocked, "options": opts, "ready": ready, "copies": used, "backends": slices.Sorted(maps.Keys(a.Cfg.Services.MemoryBackends))}, store.Fresh(r.DB, r.Actor)
}
func (a *App) backendStamp(k string) string {
	m := a.Cfg.Services.MemoryBackends[k]
	if k == "" || m.Endpoint == "" {
		return ""
	}
	return tokenHash(m.Endpoint)
}
func tomorrow(now time.Time) time.Time { return startDay(now).AddDate(0, 0, 1).Add(7 * time.Hour) }
func (a *App) configureFacts(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Recall   bool   `json:"recall"`
		Daily    bool   `json:"daily"`
		Backend  string `json:"backend"`
		Consent  bool   `json:"consent"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if (p.Daily || p.Recall || p.Backend != "") && !p.Consent || p.Backend != "" && a.backendStamp(p.Backend) == "" {
		return nil, core.Denied
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		s, e := a.factAccess(tx, r)
		if e != nil {
			return e
		}
		prior, e := s.options(tx)
		if e != nil {
			return e
		}
		if prior.Revision != p.Revision {
			return core.Conflict
		}
		opts := factOptions{Scope: s, Recall: p.Recall, Daily: p.Daily, Backend: p.Backend, ActorRevision: r.Actor.Revision, Revision: prior.Revision + 1, Stamp: a.backendStamp(p.Backend), UpdatedAt: time.Now()}
		if p.Daily {
			c, _, e := a.resolveEmployee(tx, r.Actor, s.AgentID, s.SkillID)
			if e != nil || c.Agent.RequiresReview {
				return core.Denied
			}
			next := tomorrow(time.Now())
			opts.NextReview = &next
		}
		if e = tx.Save(&opts).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.memory.configure", fmt.Sprintf("员工 #%d · 召回=%t · 回顾=%t · 内网索引=%t", s.AgentID, p.Recall, p.Daily, p.Backend != ""))
	})
}
func (s factScope) current(db *gorm.DB, v FactText) (factItem, error) {
	var items []factItem
	e := s.query(db).Where("state='active' AND layer=? AND file=? AND section=? AND label=?", v.Layer, v.File, v.Section, v.Label).Limit(1).Find(&items).Error
	if len(items) > 0 {
		return items[0], e
	}
	return factItem{}, e
}
func (s factScope) insert(db *gorm.DB, v FactText, source, journal *int64, propose bool) (factItem, error) {
	var row factItem
	if !v.valid() || (v.Layer == "workflow") != (journal != nil) {
		return row, core.Bad("请填写有效的文件、章节、键和值，勿包含敏感信息")
	}
	old, e := s.current(db, v)
	if e != nil {
		return row, e
	}
	if old.ID != 0 && old.Body == v.Body && idValue(old.JournalID) == idValue(journal) {
		return old, nil
	}
	var pending []factItem
	if e = s.query(db).Where("state='proposed' AND layer=? AND file=? AND section=? AND label=? AND body=?", v.Layer, v.File, v.Section, v.Label, v.Body).Limit(1).Find(&pending).Error; e != nil {
		return row, e
	}
	if len(pending) > 0 && pending[0].PriorID == old.ID {
		return pending[0], nil
	}
	state := "active"
	if propose || old.ID != 0 {
		state = "proposed"
	}
	var n int64
	if e = s.query(db).Model(&factItem{}).Where("state=?", state).Count(&n).Error; e != nil {
		return row, e
	}
	if n >= 128 {
		return row, core.Bad("已达到 128 条记忆或候选上限，请先整理")
	}
	row = factItem{OwnerID: s.OwnerID, AgentID: s.AgentID, SkillID: s.SkillID, FactText: v, SourceID: source, JournalID: journal, PriorID: old.ID, PriorRevision: old.Revision, Confidence: 70, Revision: 1, State: state}
	return row, db.Create(&row).Error
}
func (a *App) changeFact(r *request) (any, error) {
	var p struct {
		reference
		Action    string   `json:"action"`
		Value     FactText `json:"value"`
		JournalID *int64   `json:"journalId"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var result factItem
	e := r.manage(func(tx *gorm.DB) error {
		s, e := a.factAccess(tx, r)
		if e != nil {
			return e
		}
		if p.Action == "add" {
			if p.JournalID != nil {
				if _, e = a.journalContent(tx, r.Actor, s.AgentID, *p.JournalID); e != nil {
					return e
				}
			}
			result, e = s.insert(tx, p.Value, nil, p.JournalID, p.JournalID != nil)
			if e != nil {
				return e
			}
			if e = a.factSource(tx, r.Actor, result); e != nil {
				return e
			}
		} else {
			var row factItem
			if p.ID < 1 || s.query(tx).Where("revision=? AND state IN ('proposed','active')", p.Revision).First(&row, p.ID).Error != nil {
				return core.Conflict
			}
			if p.Action != "forget" && p.Action != "dismiss" {
				if e := a.factSource(tx, r.Actor, row); e != nil {
					return e
				}
			}
			switch p.Action {
			case "accept":
				if row.State != "proposed" {
					return core.Conflict
				}
				old, e := s.current(tx, row.FactText)
				if e != nil {
					return e
				}
				if old.ID != row.PriorID || old.Revision != row.PriorRevision {
					return core.Conflict
				}
				if old.ID > 0 {
					if e := a.factSource(tx, r.Actor, old); e != nil {
						return e
					}
					if e = tx.Model(&old).Updates(obj{"state": "replaced", "revision": old.Revision + 1}).Error; e != nil {
						return e
					}
				} else {
					var count int64
					if e = s.query(tx).Model(&factItem{}).Where("state='active'").Count(&count).Error; e != nil {
						return e
					}
					if count >= 128 {
						return core.Bad("请先整理已有记忆")
					}
				}
				row.Body = strings.TrimSpace(p.Value.Body)
				if !row.FactText.valid() {
					return core.Bad("请核对修改内容并移除敏感信息")
				}
				row.State = "active"
			case "dismiss":
				if row.State != "proposed" {
					return core.Conflict
				}
				row.State = "dismissed"
				row.Body = "已忽略"
			case "forget":
				if e = tx.Delete(&row).Error; e != nil {
					return e
				}
				result = factItem{ID: row.ID, State: "deleted"}
				return r.Audit(tx, "ai.memory.forget", fmt.Sprint(row.ID))
			case "correct", "wrong":
				if row.State != "active" {
					return core.Conflict
				}
				if p.Action == "correct" {
					row.Confidence = min(100, row.Confidence+10)
				} else {
					row.Confidence = max(0, row.Confidence-25)
				}
			default:
				return core.Bad("请选择有效操作")
			}
			row.Revision++
			if e := tx.Save(&row).Error; e != nil {
				return e
			}
			if row.State == "active" {
				result = row
			} else {
				result = factItem{ID: row.ID, State: row.State}
			}
		}
		return r.Audit(tx, "ai.memory."+p.Action, fmt.Sprintf("员工 #%d · 记忆 #%d", s.AgentID, result.ID))
	})
	return result, e
}
func (a *App) factSource(db *gorm.DB, u core.Actor, f factItem) error {
	if u.ID != f.OwnerID || !agentAllowed(u, f.AgentID, memoryCode) {
		return core.Denied
	}
	if f.JournalID != nil {
		_, e := a.journalContent(db, u, f.AgentID, *f.JournalID)
		return e
	}
	if f.SourceID != nil {
		var count int64
		e := db.Table("ai_runs r").Joins("JOIN ai_threads t ON t.id=r.thread_id AND t.state<>'trash' AND t.owner_id=r.user_id").Where("r.id=? AND r.user_id=? AND r.user_revision=? AND r.agent_id=? AND r.skill_id=? AND r.kind='chat' AND NOT r.hidden AND r.state='succeeded' AND r.file_count=0 AND r.quote_id IS NULL", *f.SourceID, u.ID, u.Revision, f.AgentID, f.SkillID).Count(&count).Error
		if e != nil {
			return e
		}
		if count != 1 {
			return core.Denied
		}
	}
	return nil
}
func (a *App) journalContent(db *gorm.DB, u core.Actor, agentID, id int64) (string, error) {
	if id <= 0 || !u.Can("ai:flow:view") || !agentAllowed(u, agentID, memoryCode) {
		return "", core.Denied
	}
	var j journalEntry
	if e := db.Where("owner_id=? AND agent_id=? AND NOT retired", u.ID, agentID).First(&j, id).Error; e != nil {
		return "", e
	}
	var x flowRun
	if e := db.Where("owner_id=? AND state='succeeded' AND user_revision=? AND origin_id IS NULL", u.ID, u.Revision).First(&x, j.RunID).Error; e != nil {
		return "", e
	}
	c, e := flowContextFor(db, x, false)
	if e != nil {
		return "", e
	}
	jobs, e := flowTasks(db, x)
	if e != nil {
		return "", e
	}
	if e = a.checkTasks(db, c, jobs); e != nil {
		return "", e
	}
	for _, d := range jobs {
		if d.State != "succeeded" {
			continue
		}
		_, who, e := a.authorizeRun(db, c.User, d)
		if e != nil {
			return "", e
		}
		var ans aiAnswer
		if json.Unmarshal([]byte(d.Output), &ans) != nil {
			return "", core.Conflict
		}
		if e = a.verifyAnswer(db.Statement.Context, db, who, d, ans); e != nil {
			return "", e
		}
	}
	env, e := computeFlow(c.Version.Spec, x, c.Version.parameters, jobs)
	if e != nil {
		return "", e
	}
	body := strings.Join(strings.Fields(env.Outputs[j.Step].Text), " ")
	if body == "" || privatePref.MatchString(body) {
		return "", core.Bad("记录无可复核的非敏感结论")
	}
	return string([]rune(body)[:min(180, utf8.RuneCountInString(body))]), nil
}
func (a *App) previewJournal(r *request) (any, error) {
	s, e := a.factAccess(r.DB, r)
	if e != nil {
		return nil, e
	}
	var p struct {
		ID int64 `json:"id"`
	}
	if e = r.BindJSON(&p); e != nil {
		return nil, e
	}
	text, e := a.journalContent(r.DB, r.Actor, s.AgentID, p.ID)
	if e != nil {
		return nil, e
	}
	return obj{"body": text}, r.Audit(r.DB, "ai.memory.journal.preview", fmt.Sprint(p.ID))
}
func (a *App) attachFacts(tx *gorm.DB, u core.Actor, d *AgentRun) error {
	if !agentAllowed(u, d.AgentID, memoryCode) || d.MemoryCount >= 6 {
		return nil
	}
	s := factScope{u.ID, d.AgentID, d.SkillID}
	opts, e := s.options(tx)
	if e != nil {
		return e
	}
	if !opts.Recall || opts.ActorRevision != u.Revision {
		return nil
	}
	var rows []factItem
	if e = s.query(tx).Where("state='active' AND confidence>=50").Order("updated_at DESC,id DESC").Limit(128).Find(&rows).Error; e != nil {
		return e
	}
	if len(rows) == 0 {
		return nil
	}
	type hit struct {
		Row    factItem
		Weight float64
	}
	candidates := []hit{}
	keyword := localindex.Embed(d.Question)
	related := a.indexMatches(tx, u, opts, d.Question)
	for _, v := range rows {
		score, _ := keyword.Similarity(localindex.Embed(v.Section + " " + v.Label + " " + v.Body))
		if v.Layer == "profile" {
			score += .26
		}
		if strings.Contains(d.Question, v.Label) {
			score += .8
		}
		if related[v.ID] {
			score += .45
		}
		if score < .11 {
			continue
		}
		candidates = append(candidates, hit{v, score * float64(v.Confidence) / 100})
	}
	slices.SortStableFunc(candidates, func(x, y hit) int {
		if x.Weight > y.Weight {
			return -1
		}
		if x.Weight < y.Weight {
			return 1
		}
		return 0
	})
	refs := []reference{}
	for _, x := range candidates {
		if a.factSource(tx, u, x.Row) != nil {
			continue
		}
		refs = append(refs, reference{x.Row.ID, x.Row.Revision})
		if len(refs) >= min(3, 6-d.MemoryCount) {
			break
		}
	}
	if len(refs) > 0 {
		d.FactRefs = core.JSON(refs)
		d.FactCount = len(refs)
	}
	return nil
}
func (a *App) recallFacts(db *gorm.DB, u core.Actor, d AgentRun) ([]string, error) {
	if d.FactCount == 0 && d.FactRefs == "" {
		return nil, nil
	}
	if d.Kind != "chat" || d.UserID != u.ID || d.Delegation != "" || d.FlowRunID != nil || d.BoardID != nil || d.TokenID != nil || d.EmbedID != nil || !agentAllowed(u, d.AgentID, memoryCode) {
		return nil, core.Denied
	}
	s := factScope{u.ID, d.AgentID, d.SkillID}
	opts, e := s.options(db)
	if e != nil {
		return nil, e
	}
	if !opts.Recall || opts.ActorRevision != u.Revision {
		return nil, core.Denied
	}
	var refs []reference
	if json.Unmarshal([]byte(d.FactRefs), &refs) != nil || len(refs) != d.FactCount || len(refs) > 3 || len(refs)+d.MemoryCount > 6 {
		return nil, core.Denied
	}
	out := []string{}
	for _, ref := range refs {
		var v factItem
		if ref.ID <= 0 || s.query(db).Where("revision=? AND state='active' AND confidence>=50", ref.Revision).First(&v, ref.ID).Error != nil || a.factSource(db, u, v) != nil {
			return nil, core.Fail(409, "引用记忆或来源已变化，请新开会话")
		}
		out = append(out, v.Label+"："+v.Body)
	}
	return out, nil
}
