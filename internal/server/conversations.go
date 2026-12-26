package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func mine(db *gorm.DB, u core.Actor) *gorm.DB {
	return db.Where("owner_id=? AND revision=?", u.ID, u.Revision)
}
func (a *App) ask(r *request) (any, error) {
	var p struct {
		Question    string            `json:"question"`
		Source      int64             `json:"sourceId"`
		Thread      int64             `json:"conversationId"`
		Answers     map[string]string `json:"answers"`
		Interactive bool              `json:"interactive"`
		Version     int64             `json:"version"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if r.Token != nil && (p.Thread != 0 || !slices.Contains(r.Token.SourceIDs, p.Source)) {
		return nil, core.Denied
	}
	p.Question = strings.TrimSpace(p.Question)
	if !core.Text(p.Question, 700) {
		return nil, core.Bad("请填写单行问题，最长 700 字")
	}
	if !a.limiter.Take("ask:"+r.Actor.Login, 25, time.Minute) {
		return nil, core.Fail(429, "问数频率过高")
	}
	v, e := loadActive(r.DB, p.Source, r.Actor)
	if e != nil {
		return nil, e
	}
	var c store.Conversation
	var prior *core.Plan
	if p.Thread != 0 {
		if e = mine(r.DB, r.Actor).First(&c, p.Thread).Error; e != nil {
			return nil, e
		}
		if c.SourceID != p.Source {
			return nil, core.Bad("切换数据源后请新建会话")
		}
		var msg store.Message
		if e = r.DB.Where("conversation_id=?", c.ID).Order("id DESC").First(&msg).Error; e != nil {
			return nil, e
		}
		if msg.ReleaseID == v.release.ID {
			var plan core.Plan
			if json.Unmarshal([]byte(msg.Plan), &plan) == nil && plan.Check(v.spec) == nil {
				prior = &plan
			}
		}
	} else {
		c = store.Conversation{OwnerID: r.Actor.ID, Revision: r.Actor.Revision, Title: agent.Clip(p.Question, 46), SourceID: p.Source}
	}
	if p.Version != 0 && p.Version != v.release.ID || len(p.Answers) > 0 && p.Version != v.release.ID {
		return nil, core.Conflict
	}
	terms, e := agent.ResolveTerms(p.Question, v.spec, p.Answers)
	if e != nil {
		return nil, e
	}
	if terms.Clarify != nil {
		if !p.Interactive || r.Token != nil {
			return nil, terms.Clarify.Error()
		}
		return obj{"clarification": terms.Clarify, "version": v.release.ID}, freshQuery(r.DB, r.Actor, v.source.ID, v.release.ID)
	}
	plan, e := a.planResolved(r.Ctx(), r.DB, r.Actor, v, a.defaultSession(r.Actor, "data"), terms, prior)
	if e != nil {
		return nil, e
	}
	out, e := a.execute(r.Ctx(), r.Actor, plan, v.release.ID)
	if e != nil {
		return nil, e
	}
	msg := store.Message{Question: p.Question, Answer: agent.Summary(out), Plan: core.JSON(plan), ReleaseID: v.release.ID}
	e = r.DB.Transaction(func(tx *gorm.DB) error {
		if er := r.tokenFresh(tx, true); er != nil {
			return er
		}
		if er := freshQuery(tx, r.Actor, p.Source, out.Version); er != nil {
			return er
		}
		if c.ID == 0 {
			if er := tx.Create(&c).Error; er != nil {
				return er
			}
		} else {
			q := mine(tx, r.Actor).Model(&c).Update("updated_at", time.Now())
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected != 1 {
				return core.Conflict
			}
		}
		msg.ConversationID = c.ID
		if er := tx.Create(&msg).Error; er != nil {
			return er
		}
		return r.Audit(tx, "ask", fmt.Sprintf("%s v%d · %s", out.SourceName, out.Version, out.Title))
	})
	if e != nil {
		return nil, e
	}
	return obj{"conversation": c, "message": msg, "result": out}, freshQuery(r.DB, r.Actor, p.Source, out.Version)
}
func (a *App) chats(r *request) (any, error) {
	list := []store.Conversation{}
	q := mine(r.DB, r.Actor)
	if !r.Actor.Admin() {
		_, ids, err := visibleCatalog(r.DB, r.Actor)
		if err != nil {
			return nil, err
		}
		q = q.Where("source_id IN ?", ids)
	}
	if id, err := strconv.ParseInt(r.Query("sourceId"), 10, 64); err == nil && id > 0 {
		q = q.Where("source_id=?", id)
	}
	if e := q.Order("updated_at DESC").Limit(50).Find(&list).Error; e != nil {
		return nil, e
	}
	return list, nil
}
func (a *App) history(r *request) (any, error) {
	var c store.Conversation
	if e := mine(r.DB, r.Actor).First(&c, r.ID()).Error; e != nil {
		return nil, e
	}
	v, e := loadActive(r.DB, c.SourceID, r.Actor)
	if e != nil {
		return nil, e
	}
	list := []store.Message{}
	if e = r.DB.Where("conversation_id=?", c.ID).Order("id DESC").Limit(60).Find(&list).Error; e != nil {
		return nil, e
	}
	msgs := []obj{}
	for i := len(list) - 1; i >= 0; i-- {
		m := list[i]
		var p core.Plan
		if m.ReleaseID != v.release.ID || json.Unmarshal([]byte(m.Plan), &p) != nil || p.Check(v.spec) != nil {
			m.Answer = "数据版本或可见范围已变化，请重新提问。"
			msgs = append(msgs, obj{"message": m})
			continue
		}
		msgs = append(msgs, obj{"message": m, "plan": p})
	}
	return msgs, freshQuery(r.DB, r.Actor, c.SourceID, v.release.ID)
}
func (a *App) deleteChat(r *request) (any, error) {
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		rs := mine(tx, r.Actor).Delete(&store.Conversation{}, r.ID())
		if rs.Error != nil {
			return rs.Error
		}
		if rs.RowsAffected != 1 {
			return core.Missing
		}
		return r.Audit(tx, "chat.delete", fmt.Sprint(r.ID()))
	})
}
func visibleDocs(db *gorm.DB, u core.Actor) *gorm.DB {
	q := db.Model(&store.Document{}).Where("NOT retired")
	if u.Admin() {
		return q
	}
	if !u.Can(u.Action) {
		return q.Where("FALSE")
	}
	if u.Access.Limits.Documents != nil {
		q = q.Where("id IN ?", u.Access.Limits.Documents)
	}
	grants := db.Session(&gorm.Session{NewDB: true}).Where("FALSE")
	for _, g := range u.Access.Grants {
		if !g.Has(u.Action) {
			continue
		}
		levels := []string{"member"}
		if g.Allows("manager") {
			levels = append(levels, "manager")
		}
		if g.Allows("admin") {
			levels = append(levels, "admin")
		}
		sub := db.Session(&gorm.Session{NewDB: true}).Where("level IN ?", levels)
		if g.Documents != nil {
			sub = sub.Where("id IN ?", g.Documents)
		}
		switch g.Scope {
		case "self":
			sub = sub.Where("owner_id=? AND (dept=? OR dept='*')", u.ID, u.Dept)
		case "department":
			sub = sub.Where("(dept=? OR dept='*')", u.Dept)
		case "tree", "selected":
			sub = sub.Where("(dept IN ? OR dept='*')", g.Departments)
		case "all":
		default:
			continue
		}
		grants = grants.Or(sub)
	}
	return q.Where(grants)
}
func (a *App) documents(r *request) (any, error) {
	list := []store.Document{}
	q := visibleDocs(r.DB, r.Actor)
	if s := strings.TrimSpace(r.Query("q")); s != "" {
		kw := "%" + s + "%"
		q = q.Where("(title ILIKE ? OR body ILIKE ?)", kw, kw)
	}
	if e := q.Order("updated_at desc").Limit(80).Find(&list).Error; e != nil {
		return nil, e
	}
	return list, nil
}
func (a *App) saveDoc(r *request) (any, error) {
	var p struct {
		Title    string `json:"title"`
		Body     string `json:"body"`
		Dept     string `json:"department"`
		Level    string `json:"level"`
		Revision int64  `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 100) || !core.Text(p.Dept, 48) || !core.Level(p.Level) || strings.TrimSpace(p.Body) == "" || utf8.RuneCountInString(p.Body) > 50000 || strings.ContainsRune(p.Body, 0) {
		return nil, core.Bad("请填写标题、可见部门及 5 万字内的正文")
	}
	if !r.Actor.Admin() && (p.Dept != r.Actor.Dept || !r.Actor.DocumentVisible(r.ID(), r.Actor.ID, p.Dept, p.Level, r.Actor.Action) || p.Dept == "*") {
		return nil, core.Denied
	}
	var d store.Document
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		if r.Request.Method == "PUT" {
			if e := visibleDocs(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, r.ID()).Error; e != nil {
				return e
			}
			if d.Managed || !r.Actor.Admin() && d.OwnerID != r.Actor.ID {
				return core.Denied
			}
			if d.Revision != p.Revision {
				return core.Conflict
			}
		} else {
			d.OwnerID = r.Actor.ID
		}
		if d.PageCount > 0 && d.Body != p.Body {
			return core.Bad("请重新按页导入以保留原文位置")
		}
		d.Title = p.Title
		d.Body = p.Body
		d.Dept = p.Dept
		d.Level = p.Level
		d.Revision++
		if e := tx.Save(&d).Error; e != nil {
			return e
		}
		var pages []evidencePage
		if d.PageCount > 0 {
			if e := tx.Where("document_id=?", d.ID).Order("page").Find(&pages).Error; e != nil {
				return e
			}
		}
		if e := indexDocument(tx, d, pages); e != nil {
			return e
		}
		return r.Audit(tx, "document.save", fmt.Sprint(d.ID))
	})
	return d, err
}
func (a *App) deleteDoc(r *request) (any, error) {
	var p struct {
		Revision int64 `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		q := visibleDocs(tx, r.Actor).Where("NOT managed AND revision=?", p.Revision)
		if !r.Actor.Admin() {
			q = q.Where("owner_id=?", r.Actor.ID)
		}
		rs := q.Delete(&store.Document{}, r.ID())
		if rs.Error != nil {
			return rs.Error
		}
		if rs.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "document.delete", fmt.Sprint(r.ID()))
	})
}
func (a *App) search(r *request) (any, error) {
	var p struct {
		Q      string `json:"query"`
		Answer bool   `json:"answer"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Q, 500) {
		return nil, core.Bad("请输入检索内容")
	}
	if !a.limiter.Take("knowledge:"+r.Actor.Login, 40, time.Minute) {
		return nil, core.Fail(429, "请求过于频繁")
	}
	ctx, cancel := context.WithTimeout(r.Ctx(), 55*time.Second)
	defer cancel()
	result, err := lookupKnowledge(ctx, r.DB, r.Actor, a.services(), a.defaultSession(r.Actor, "knowledge"), p.Q, p.Answer)
	if err != nil {
		return nil, err
	}
	if e := r.Audit(r.DB, "knowledge.search", fmt.Sprintf("命中 %d 个片段，引用 %d 处", len(result.Items), len(result.Quotes))); e != nil {
		return nil, e
	}
	return result, store.Fresh(r.DB, r.Actor)
}

type knowledgeEvidence struct {
	Items   []agent.Hit   `json:"items"`
	Warning string        `json:"warning"`
	Quotes  []agent.Quote `json:"quotes"`
}

// Remote credentials are scoped to a department and a legacy role. A
// narrowed employee grant must not inherit a broader, unrelated role's key.
// Document allowlists and self-only grants cannot map to whole remote bases.
func knowledgeIdentity(u core.Actor) (core.Actor, bool) {
	if u.Action != "knowledge:document:search" || !u.Can(u.Action) || u.Access.Limits.Documents != nil {
		return u, false
	}
	for _, g := range u.Access.Grants {
		if !g.Has(u.Action) || g.Documents != nil || !g.Allows(u.Role) {
			continue
		}
		switch g.Scope {
		case "all", "department":
			return u, true
		case "tree", "selected":
			if slices.Contains(g.Departments, u.Dept) {
				return u, true
			}
		}
	}
	return u, false
}

func lookupKnowledge(ctx context.Context, db *gorm.DB, u core.Actor, services config.Services, models modelSession, question string, answer bool) (*knowledgeEvidence, error) {
	return lookupScopedKnowledge(ctx, db, u, services, models, question, answer, "")
}
func lookupScopedKnowledge(ctx context.Context, db *gorm.DB, u core.Actor, services config.Services, models modelSession, question string, answer bool, scope string) (*knowledgeEvidence, error) {
	if scope == "off" {
		return nil, core.Denied
	}
	focus := question
	if answer {
		focus = agent.Focus(question)
	}
	var remote []agent.Hit
	var err error
	if remoteUser, ok := knowledgeIdentity(u); ok && scope != "local" {
		remote, err = agent.Search(ctx, services, remoteUser, question)
	}
	hits := []agent.Hit{}
	if scope != "remote" {
		local, e := searchLocal(db, u, focus)
		if e != nil {
			return nil, e
		}
		hits = append(hits, local...)
	}
	versions := map[int64]int64{}
	ids := make([]int64, 0, len(hits))
	for _, h := range hits {
		id, e := strconv.ParseInt(h.ID, 10, 64)
		if e != nil {
			return nil, core.Conflict
		}
		versions[id] = h.Revision
		ids = append(ids, id)
	}
	warnings := []string{}
	if len(hits) > 0 && services.Vector.Endpoint != "" {
		if e := store.Fresh(db, u); e != nil {
			return nil, e
		}
		if ranked, e := agent.Rerank(ctx, services.Vector, focus, hits); e == nil {
			hits = ranked
		} else {
			warnings = append(warnings, "向量服务未完成重排，已保留本地检索顺序")
		}
	}
	hits = append(hits, remote...)
	if err != nil {
		_, msg := core.Public(err)
		warnings = append(warnings, msg)
	}
	var quotes []agent.Quote
	if answer && len(hits) > 0 {
		model := models.primary()
		if model.KnowledgeAnswers && model.Endpoint != "" {
			if er := store.Fresh(db, u); er != nil {
				return nil, er
			}
			quotes, err = models.extract(ctx, question, hits)
			if err != nil {
				warnings = append(warnings, "未获得可验证的模型摘录，已保留授权原文")
			}
		}
		if len(quotes) == 0 {
			quotes = agent.LocalQuotes(focus, hits)
		}
	}
	// A slow remote model must not resurrect deleted or revoked local text.
	if len(ids) > 0 {
		var check []store.Document
		if e := visibleDocs(db, u).Select("id", "revision").Where("id IN ?", ids).Find(&check).Error; e != nil {
			return nil, e
		}
		if len(check) != len(ids) {
			return nil, core.Conflict
		}
		for _, d := range check {
			if versions[d.ID] != d.Revision {
				return nil, core.Conflict
			}
		}
	}
	return &knowledgeEvidence{Items: hits, Warning: strings.Join(warnings, "。"), Quotes: quotes}, store.Fresh(db, u)
}

func (a *App) planQuestion(ctx context.Context, db *gorm.DB, u core.Actor, v current, models modelSession, question string, prior *core.Plan) (core.Plan, error) {
	terms, e := agent.ResolveTerms(question, v.spec, nil)
	if e != nil {
		return core.Plan{}, e
	}
	if terms.Clarify != nil {
		return core.Plan{}, terms.Clarify.Error()
	}
	return a.planResolved(ctx, db, u, v, models, terms, prior)
}

func checkQuestionScope(u core.Actor, question string) error {
	if !u.Admin() {
		for _, k := range []string{"所有部门", "其他部门", "全部部门", "全公司", "跨部门", "所有区域", "管理员身份"} {
			if strings.Contains(question, k) {
				return core.Denied
			}
		}
	}
	return nil
}
func (a *App) planResolved(ctx context.Context, db *gorm.DB, u core.Actor, v current, models modelSession, terms agent.Terms, prior *core.Plan) (core.Plan, error) {
	question := terms.Question
	if e := checkQuestionScope(u, question); e != nil {
		return core.Plan{}, e
	}
	source := v.source.ID
	var planner agent.Planner = agent.Local{Values: func(ctx context.Context, plan core.Plan) ([]string, error) {
		if e := a.acquire(ctx); e != nil {
			return nil, e
		}
		defer a.releaseSlot()
		if e := freshQuery(db, u, source, v.release.ID); e != nil {
			return nil, e
		}
		scoped, er := v.raw.Bind(u, plan, "")
		if er != nil {
			return nil, er
		}
		rows, e := a.Rill.Query(ctx, v.release.ID, scoped, plan)
		if e != nil {
			return nil, e
		}
		var values []string
		for _, row := range rows {
			if val, ok := row[plan.Group].(string); ok && val != "" {
				values = append(values, val)
			}
		}
		return values, nil
	}}
	if models.primary().Endpoint != "" {
		planner = models
	}
	planCtx, cancel := context.WithTimeout(ctx, 32*time.Second)
	defer cancel()
	plan, err := planner.Plan(planCtx, agent.Input{Query: question, Source: source, Spec: v.spec, Today: time.Now().In(config.Shanghai), Prior: prior})
	if err == nil {
		err = terms.Check(plan.Metrics)
	}
	return plan, err
}
