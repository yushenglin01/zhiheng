package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type thread struct {
	ID            int64     `json:"id"`
	OwnerID       int64     `json:"-"`
	OwnerRevision int64     `json:"-"`
	AgentID       int64     `json:"agentId"`
	SkillID       int64     `json:"skillId"`
	SourceID      *int64    `json:"sourceId,omitempty"`
	OverrideID    *int64    `json:"overrideId,omitempty"`
	Title         string    `json:"title"`
	State         string    `json:"state"`
	Pinned        bool      `json:"pinned"`
	Revision      int64     `json:"revision"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (thread) TableName() string { return "ai_threads" }
func (a *App) threadRoutes(g *gin.RouterGroup) {
	const run = "ai:agent:run"
	g.GET("/agents/:id/activity", a.wrap(run, a.employeeBoards))
	g.GET("/agents/:id/threads", a.wrap(run, a.threadList))
	g.GET("/threads/:id", a.wrap(run, a.readThread))
	g.GET("/threads/:id/queue", a.wrap(run, a.threadQueue))
	g.POST("/threads/:id/queue", a.wrap(run, a.enqueueTurn))
	g.DELETE("/threads/:id/queue", a.wrap(run, a.cancelQueuedTurn))
	g.PUT("/threads/:id", a.wrap(run, a.changeThread))
	g.POST("/threads/:id/rewind", a.wrap(run, a.rewind))
	g.POST("/threads/batch", a.wrap(run, a.batchThread))
	g.POST("/files/page", a.wrap("ai:agent:route", a.readChatPage))
	g.POST("/files/preview", a.wrap("ai:agent:attach", a.previewFile))
	g.GET("/runs/:id/files", a.wrap("ai:agent:attach", a.runFiles))
	g.GET("/reviews/:id/files", a.wrap("ai:review:decide", a.reviewFiles))
}
func threadQuery(db *gorm.DB, u core.Actor) *gorm.DB {
	return db.Where("owner_id=? AND owner_revision=?", u.ID, u.Revision)
}
func (a *App) getThread(db *gorm.DB, u core.Actor, id int64, lock bool) (thread, error) {
	var v thread
	q := threadQuery(db, u)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.First(&v, id).Error; e != nil {
		return v, e
	}
	if !agentAllowed(u, v.AgentID, "ai:agent:run") {
		return v, core.Denied
	}
	return v, nil
}
func (a *App) threadList(r *request) (any, error) {
	if !agentAllowed(r.Actor, r.ID(), "ai:agent:run") {
		return nil, core.Denied
	}
	state := r.DefaultQuery("state", "open")
	text := strings.TrimSpace(r.Query("q"))
	if !slices.Contains([]string{"open", "archive", "trash"}, state) || utf8.RuneCountInString(text) > 80 {
		return nil, core.Bad("会话筛选条件无效")
	}
	page, e := strconv.Atoi(r.DefaultQuery("page", "1"))
	if e != nil || page < 1 || page > 10000 {
		return nil, core.Bad("无效页码")
	}
	query := threadQuery(r.DB, r.Actor).Where("agent_id=? AND state=?", r.ID(), state)
	if text != "" {
		query = query.Where("strpos(lower(title),lower(?))>0 OR EXISTS (SELECT 1 FROM ai_runs x WHERE x.thread_id=ai_threads.id AND NOT x.hidden AND strpos(lower(x.question),lower(?))>0)", text, text)
	}
	var rows []thread
	if e := query.Order("pinned DESC,updated_at DESC,id DESC").Limit(31).Offset((page - 1) * 30).Find(&rows).Error; e != nil {
		return nil, e
	}
	return obj{"items": rows[:min(30, len(rows))], "more": len(rows) > 30}, store.Fresh(r.DB, r.Actor)
}
func (a *App) readThread(r *request) (any, error) {
	v, e := a.getThread(r.DB, r.Actor, r.ID(), false)
	if e != nil {
		return nil, e
	}
	if v.State == "trash" {
		return nil, core.Missing
	}
	q := r.DB.Where("thread_id=? AND user_id=? AND user_revision=? AND NOT hidden", v.ID, r.Actor.ID, r.Actor.Revision)
	if id := r.Query("before"); id != "" {
		before, err := strconv.ParseInt(id, 10, 64)
		if err != nil || before < 1 {
			return nil, core.Bad("会话位置无效")
		}
		q = q.Where("id<?", before)
	}
	var rows []AgentRun
	if e := q.Order("id DESC").Limit(13).Find(&rows).Error; e != nil {
		return nil, e
	}
	items := []obj{}
	refs := []preferenceRef{}
	for i, d := range rows[:min(12, len(rows))] {
		_, who, e := a.authorizeRun(r.DB, r.Actor, d)
		if e != nil {
			return nil, e
		}
		if i == 0 && d.MemoryRefs != "" {
			if e := json.Unmarshal([]byte(d.MemoryRefs), &refs); e != nil {
				return nil, e
			}
		}
		entry := obj{"run": d, "question": d.Question}
		if d.State == "succeeded" {
			var out aiAnswer
			if e := json.Unmarshal([]byte(d.Output), &out); e != nil {
				return nil, e
			}
			if e := a.verifyAnswer(r.Ctx(), r.DB, who, d, out); e != nil {
				return nil, e
			}
			entry["answer"] = out
		}
		items = append(items, entry)
	}
	slices.Reverse(items)
	if e := r.Audit(r.DB, "ai.thread.read", fmt.Sprintf("#%d · %d", v.ID, len(items))); e != nil {
		return nil, e
	}
	return obj{"thread": v, "items": items, "more": len(rows) > 12, "memories": refs}, store.Fresh(r.DB, r.Actor)
}
func threadIdle(db *gorm.DB, t int64) error {
	var n int64
	if e := db.Model(&AgentRun{}).Where("thread_id=? AND state IN ('running','pending','queued')", t).Count(&n).Error; e != nil {
		return e
	}
	if n == 0 {
		if e := db.Model(&queuedTurn{}).Where("thread_id=? AND state='waiting'", t).Count(&n).Error; e != nil {
			return e
		}
	}
	if n > 0 {
		return core.Fail(409, "会话仍有未结束的请求，请先完成或取消")
	}
	return nil
}
func (a *App) changeThread(r *request) (any, error) {
	var p struct {
		Title    string `json:"title"`
		Pinned   bool   `json:"pinned"`
		Revision int64  `json:"revision"`
		State    string `json:"state"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 80) || !slices.Contains([]string{"open", "archive", "trash"}, p.State) {
		return nil, core.Bad("请检查会话标题和状态")
	}
	var v thread
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		var err error
		v, err = a.getThread(tx, r.Actor, r.ID(), true)
		if err != nil {
			return err
		}
		if v.Revision != p.Revision {
			return core.Conflict
		}
		if p.State != v.State {
			if e := threadIdle(tx, v.ID); e != nil {
				return e
			}
		}
		v.State = p.State
		v.Title = p.Title
		v.Pinned = p.Pinned
		v.Revision++
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		if e := tx.Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.thread.update", fmt.Sprintf("#%d · %s", v.ID, v.State))
	})
	return v, e
}
func (a *App) batchThread(r *request) (any, error) {
	var p struct {
		Items []reference `json:"items"`
		State string      `json:"state"`
	}
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if len(p.Items) == 0 || len(p.Items) > 30 || !slices.Contains([]string{"open", "archive", "trash"}, p.State) {
		return nil, core.Bad("每次最多操作 30 个会话")
	}
	slices.SortFunc(p.Items, func(a, b reference) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		for _, item := range p.Items {
			if item.ID <= 0 {
				return core.Bad("无效会话编号")
			}
			t, e := a.getThread(tx, r.Actor, item.ID, true)
			if e != nil {
				return e
			}
			if item.Revision != t.Revision {
				return core.Conflict
			}
			if e := threadIdle(tx, t.ID); e != nil {
				return e
			}
			t.State = p.State
			t.Revision++
			if e = tx.Save(&t).Error; e != nil {
				return e
			}
		}
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		return r.Audit(tx, "ai.thread.batch", fmt.Sprintf("%d · %s", len(p.Items), p.State))
	})
}
func (a *App) rewind(r *request) (any, error) {
	var p struct {
		RunID    int64 `json:"runId"`
		Revision int64 `json:"revision"`
	}
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		v, e := a.getThread(tx, r.Actor, r.ID(), true)
		if e != nil {
			return e
		}
		if v.State != "open" || v.Revision != p.Revision {
			return core.Conflict
		}
		if e = threadIdle(tx, v.ID); e != nil {
			return e
		}
		var row AgentRun
		if e = tx.Where("thread_id=? AND NOT hidden AND state='succeeded'", v.ID).First(&row, p.RunID).Error; e != nil {
			return e
		}
		if _, _, e = a.authorizeRun(tx, r.Actor, row); e != nil {
			return e
		}
		if e = tx.Model(&AgentRun{}).Where("thread_id=? AND id>? AND NOT hidden", v.ID, row.ID).Update("hidden", true).Error; e != nil {
			return e
		}
		v.Revision++
		if e = tx.Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.thread.rewind", fmt.Sprintf("#%d · #%d", v.ID, row.ID))
	})
}
func (a *App) joinThread(tx *gorm.DB, u core.Actor, p runInput, d *AgentRun) error {
	if p.ThreadID == nil {
		if p.ReplaceID != nil || p.QuoteID != nil {
			return core.Bad("请在原会话操作")
		}
		title := []rune(strings.Join(strings.Fields(d.Question), " "))
		if len(title) == 0 || !core.Text(string(title[:min(42, len(title))]), 80) {
			title = []rune("新会话")
		}
		t := thread{OwnerID: u.ID, OwnerRevision: u.Revision, Title: string(title[:min(42, len(title))]), State: "open", Revision: 1, AgentID: d.AgentID, SkillID: d.SkillID, SourceID: d.SourceID, OverrideID: d.OverrideID}
		if err := tx.Create(&t).Error; err != nil {
			return err
		}
		d.ThreadID = &t.ID
		return nil
	}
	t, e := a.getThread(tx, u, *p.ThreadID, true)
	if e != nil {
		return e
	}
	if t.State != "open" || t.AgentID != d.AgentID || t.SkillID != d.SkillID || idValue(t.SourceID) != idValue(d.SourceID) {
		return core.Conflict
	}
	if idValue(t.OverrideID) != idValue(d.OverrideID) {
		if !p.ChangeModel || d.Kind != "chat" {
			return core.Conflict
		}
		t.OverrideID = d.OverrideID
	}
	if e := threadIdle(tx, t.ID); e != nil {
		return e
	}
	d.ThreadID = &t.ID
	if p.ReplaceID != nil {
		if d.Kind == "tool" {
			return core.Bad("工具操作不支持重新生成，请重新提交审批")
		}
		var last AgentRun
		if e = tx.Where("thread_id=? AND NOT hidden", t.ID).Order("id DESC").First(&last).Error; e != nil {
			return e
		}
		if last.ID != *p.ReplaceID || last.FileStamp != d.FileStamp || last.FileRoute != d.FileRoute || last.FileCount > 0 && !p.ReuseFiles || idValue(last.QuoteID) != idValue(d.QuoteID) || last.QuoteFragment != d.QuoteFragment || last.Question != d.Question || idValue(last.PreviousID) != idValue(d.PreviousID) {
			return core.Conflict
		}
		if e = tx.Model(&last).Update("hidden", true).Error; e != nil {
			return e
		}
	}
	if d.Kind == "chat" || d.Kind == "data" {
		var last AgentRun
		e = tx.Select("id").Where("thread_id=? AND NOT hidden AND state='succeeded'", t.ID).Order("id DESC").First(&last).Error
		if e != nil && !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if idValue(p.PreviousID) != last.ID {
			return core.Fail(409, "会话已在其他窗口变化，请重新打开")
		}
	}
	if d.QuoteID != nil {
		if _, e := quotedText(tx, *d); e != nil {
			return e
		}
	}
	t.Revision++
	return tx.Save(&t).Error
}
func quotedText(tx *gorm.DB, d AgentRun) (string, error) {
	if d.QuoteID == nil {
		return "", nil
	}
	if d.Kind != "chat" || d.ThreadID == nil || idValue(d.QuoteID) <= 0 {
		return "", core.Denied
	}
	prev, e := previousRun(tx, d, *d.QuoteID)
	if e != nil {
		return "", e
	}
	if prev.Hidden || idValue(prev.ThreadID) != *d.ThreadID {
		return "", core.Denied
	}
	var ans aiAnswer
	if e := json.Unmarshal([]byte(prev.Output), &ans); e != nil {
		return "", e
	}
	if d.QuoteFragment != "" {
		if !strings.Contains(ans.Text, d.QuoteFragment) {
			return "", core.Bad("引用的片段与原文不一致")
		}
		return d.QuoteFragment, nil
	}
	return agent.Clip(ans.Text, 2000), nil
}
