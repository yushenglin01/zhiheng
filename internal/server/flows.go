package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/workflow"
)

func (a *App) flowRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai")
	g.GET("/agents/:id/journal", a.wrap("ai:agent:memory", a.flowJournal))
	g.DELETE("/journal/:id", a.wrap("ai:agent:memory", a.retireJournal))
	for _, x := range []struct {
		method, path, action string
		handler              endpoint
	}{
		{"GET", "/flows", "view", a.flows},
		{"POST", "/flows/diagnose", "edit", a.inspectFlow},
		{"GET", "/flows/recipients", "send", a.flowRecipients},
		{"POST", "/flows", "edit", a.saveFlow},
		{"POST", "/flows/preflight", "edit", a.preflightFlow},
		{"PUT", "/flows/:id", "edit", a.saveFlow},
		{"DELETE", "/flows/:id", "edit", a.deleteFlow},
		{"GET", "/flows/:id/inputs", "run", a.flowInputs},
		{"GET", "/flows/:id/versions", "edit", a.flowVersions},
		{"POST", "/flows/:id/publish", "publish", a.publishFlow},
		{"POST", "/flows/:id/pause", "publish", a.pauseFlow},
		{"POST", "/flows/:id/token", "hook", a.flowToken},
		{"POST", "/flows/:id/run", "run", a.startFlow},
		{"GET", "/flow-runs", "view", a.flowRuns},
		{"GET", "/flow-runs/:id", "view", a.flowDetail},
		{"GET", "/flow-runs/:id/export", "export", a.exportFlow},
		{"POST", "/flow-runs/:id/review", "review", a.flowReview},
		{"POST", "/flow-runs/:id/cancel", "run", a.cancelFlow},
	} {
		g.Handle(x.method, x.path, a.wrap("ai:flow:"+x.action, x.handler))
	}
	api.POST("/triggers/:id", a.wrap("public", a.triggerFlow))
}

type flow struct {
	ID        int64         `json:"id"`
	OwnerID   int64         `json:"-"`
	Revision  int64         `json:"revision"`
	Version   int64         `json:"version"`
	Dirty     bool          `json:"dirty"`
	Enabled   bool          `json:"enabled"`
	Draft     workflow.Spec `gorm:"serializer:json" json:"draft"`
	HookHash  string        `json:"-"`
	HasHook   bool          `gorm:"-" json:"hasHook"`
	NextAt    *time.Time    `json:"nextAt,omitempty"`
	Issue     string        `json:"issue,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

func (flow) TableName() string { return "ai_flows" }

type publication struct {
	parameters   map[string]string
	FlowID       int64             `json:"flowId"`
	Version      int64             `json:"version"`
	UserRevision int64             `json:"-"`
	Spec         workflow.Spec     `gorm:"serializer:json" json:"spec"`
	Stamps       map[string]string `gorm:"serializer:json" json:"-"`
	Recipients   map[int64]int64   `gorm:"serializer:json" json:"-"`
	CreatedAt    time.Time         `json:"createdAt"`
}

func (publication) TableName() string { return "ai_flow_versions" }
func published(tx *gorm.DB, id, version int64) (publication, error) {
	var v publication
	e := tx.Where("flow_id=? AND version=?", id, version).Take(&v).Error
	return v, e
}
func ownFlow(tx *gorm.DB, r *request, revision int64) (flow, error) {
	var f flow
	e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", r.Actor.ID).First(&f, r.ID()).Error
	if e == nil && f.Revision != revision {
		e = core.Conflict
	}
	return f, e
}
func (a *App) flows(r *request) (any, error) {
	out := []flow{}
	if e := r.DB.Where("owner_id=?", r.Actor.ID).Order("updated_at DESC").Limit(100).Find(&out).Error; e != nil {
		return nil, e
	}
	for i := range out {
		out[i].HasHook = out[i].HookHash != ""
	}
	return out, nil
}
func (a *App) flowInputs(r *request) (any, error) {
	var f flow
	if e := r.DB.Where("owner_id=? AND enabled", r.Actor.ID).First(&f, r.ID()).Error; e != nil {
		return nil, e
	}
	v, e := published(r.DB, f.ID, f.Version)
	if e != nil {
		return nil, e
	}
	if e = flowActions(r.Actor, v.Spec, "run"); e != nil {
		return nil, e
	}
	if v.Spec.Inputs == nil {
		return []workflow.Parameter{}, nil
	}
	return v.Spec.Inputs, nil
}
func (a *App) flowVersions(r *request) (any, error) {
	var f flow
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&f, r.ID()).Error; e != nil {
		return nil, e
	}
	out := []publication{}
	e := r.DB.Where("flow_id=?", f.ID).Order("version desc").Limit(50).Find(&out).Error
	return out, e
}

func (a *App) flowRecipients(r *request) (any, error) {
	type recipient struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Dept string `json:"department"`
	}
	out := []recipient{}
	q := r.DB.Table("users u").Select("u.id,u.name,u.dept").Where(`u.id<>? AND u.active AND NOT u.must_change
  AND EXISTS (SELECT 1 FROM access_members m JOIN access_roles rol ON rol.id=m.role_id WHERE m.user_id=u.id AND rol.active
  AND ((rol.builtin AND rol.code='admin') OR rol.policy->'codes' @> '["ai:flow:receive"]'::jsonb))`, r.Actor.ID)
	if !r.Actor.Admin() {
		q = q.Where("u.dept=? AND u.role<>'admin'", r.Actor.Dept)
	}
	if word := strings.TrimSpace(r.Query("q")); word != "" {
		if !core.Text(word, 48) {
			return nil, core.Bad("检索姓名最多 48 字")
		}
		q = q.Where("strpos(u.name,?)>0", word)
	}
	e := q.Order("u.id").Limit(250).Scan(&out).Error
	return out, e
}
func (a *App) saveFlow(r *request) (any, error) {
	var p struct {
		Revision int64         `json:"revision"`
		Draft    workflow.Spec `json:"draft"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	for i, n := range p.Draft.Nodes {
		if n.Needs == nil {
			p.Draft.Nodes[i].Needs = []string{}
		}
	}
	if e := p.Draft.Validate(); e != nil {
		return nil, e
	}
	var f flow
	e := r.manage(func(tx *gorm.DB) error {
		if e := flowActions(r.Actor, p.Draft, "edit"); e != nil {
			return e
		}
		if r.ID() > 0 {
			var e error
			if f, e = ownFlow(tx, r, p.Revision); e != nil {
				return e
			}
			f.Draft = p.Draft
			f.Dirty = true
			f.Revision++
			if e := tx.Save(&f).Error; e != nil {
				return e
			}
		} else {
			if p.Revision != 0 {
				return core.Conflict
			}
			var count int64
			if e := tx.Model(&flow{}).Where("owner_id=?", r.Actor.ID).Count(&count).Error; e != nil {
				return e
			}
			if count >= 100 {
				return core.Bad("单人最多保存 100 个工作流")
			}
			f = flow{OwnerID: r.Actor.ID, Draft: p.Draft, Revision: 1, Dirty: true}
			if e := tx.Create(&f).Error; e != nil {
				return e
			}
		}
		f.HasHook = f.HookHash != ""
		return r.Audit(tx, "ai.flow.save", fmt.Sprintf("#%d r%d", f.ID, f.Revision))
	})
	return f, e
}
func (a *App) deleteFlow(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, revision int64) error {
		f, e := ownFlow(tx, r, revision)
		if e != nil {
			return e
		}
		if f.Version != 0 {
			return core.Bad("已发布的工作流需保留版本与审计，请使用停用")
		}
		if e := tx.Delete(&f).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.flow.delete", fmt.Sprint(f.ID))
	})
}

// The same checks run again inside the publication transaction. Preflight
// never creates jobs, calls a model or reserves a revision.
func (a *App) checkFlow(tx *gorm.DB, actor core.Actor, draft workflow.Spec, action string) (publication, error) {
	compiled, e := draft.Compile()
	if e != nil {
		return publication{}, e
	}
	if e := flowActions(actor, draft, action); e != nil {
		return publication{}, e
	}
	v := publication{UserRevision: actor.Revision, Spec: compiled, Stamps: map[string]string{}, Recipients: map[int64]int64{}}
	if _, e := a.flowJobs(tx, actor, &v, false, true); e != nil {
		return publication{}, e
	}
	for _, id := range v.Spec.Recipients {
		u, e := flowUser(tx, id, 0)
		if e != nil || !maySendTo(actor, u) {
			return publication{}, core.Bad("请检查收件人的账号、部门和工作流接收权限")
		}
		if _, e := a.flowJobs(tx, u, &v, true, false); e != nil {
			return publication{}, core.Bad("有收件人无权使用所选员工、技能或数据源")
		}
		v.Recipients[id] = u.Revision
	}

	return v, nil
}
func (a *App) preflightFlow(r *request) (any, error) {
	var draft workflow.Spec
	if err := r.BindJSON(&draft); err != nil {
		return nil, err
	}
	if !a.limiter.Take("flow-validation:"+r.Actor.Login, 40, time.Minute) {
		return nil, core.Fail(429, "请稍后再检查流程")
	}
	v, e := a.checkFlow(r.DB, r.Actor, draft, "edit")
	if e != nil {
		return nil, e
	}
	next, e := draft.Schedule.Next(time.Now())
	return obj{"nodes": len(v.Spec.Nodes), "recipients": len(v.Recipients), "next": next}, e
}
func (a *App) publishFlow(r *request) (any, error) {
	var p revisionBody
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var f flow
	e := r.manage(func(tx *gorm.DB) error {
		var e error
		if f, e = ownFlow(tx, r, p.Revision); e != nil {
			return e
		}
		v, e := a.checkFlow(tx, r.Actor, f.Draft, "publish")
		if e != nil {
			return e
		}
		v.FlowID, v.Version = f.ID, f.Version+1
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		f.Version = v.Version
		f.Revision++
		f.Dirty = false
		f.Enabled = true
		f.HookHash = ""
		f.Issue = ""
		f.NextAt, e = f.Draft.Schedule.Next(time.Now())
		if e != nil {
			return e
		}
		if e := tx.Save(&f).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.flow.publish", fmt.Sprintf("#%d v%d", f.ID, f.Version))
	})
	return f, e
}
func (a *App) pauseFlow(r *request) (any, error) {
	var p revisionBody
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var f flow
	e := r.manage(func(tx *gorm.DB) error {
		var e error
		if f, e = ownFlow(tx, r, p.Revision); e != nil {
			return e
		}
		if !f.Enabled {
			return core.Conflict
		}
		f.Enabled = false
		f.HookHash = ""
		f.NextAt = nil
		f.Revision++
		if e := tx.Save(&f).Error; e != nil {
			return e
		}
		if e := tx.Model(&flowRun{}).Where("flow_id=? AND next_check IS NOT NULL", f.ID).Update("next_check", time.Now()).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.flow.pause", fmt.Sprint(f.ID))
	})
	return f, e
}

func tokenHash(token string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(token))) }
func (a *App) flowToken(r *request) (any, error) {
	var p struct {
		Revision int64 `json:"revision"`
		Revoke   bool  `json:"revoke"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var value string
	var f flow
	err := r.manage(func(tx *gorm.DB) error {
		var e error
		if f, e = ownFlow(tx, r, p.Revision); e != nil {
			return e
		}
		if !f.Enabled {
			return core.Conflict
		}
		f.HookHash = ""
		action := "ai.flow.revoke"
		if !p.Revoke {
			v, e := published(tx, f.ID, f.Version)
			if e != nil {
				return e
			}
			if v.UserRevision != r.Actor.Revision || flowActions(r.Actor, v.Spec, "hook") != nil {
				return core.Denied
			}
			value = rand.Text()
			f.HookHash = tokenHash(value)
			action = "ai.flow.rotate"
		}
		f.Revision++
		if e := tx.Save(&f).Error; e != nil {
			return e
		}
		return r.Audit(tx, action, fmt.Sprintf("#%d v%d", f.ID, f.Version))
	})
	return obj{"token": value, "revision": f.Revision}, err
}
func (a *App) startFlow(r *request) (any, error) {
	var p struct {
		Key     string            `json:"key"`
		Inputs  map[string]string `json:"inputs,omitempty"`
		Version int64             `json:"version"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !jobID.MatchString(p.Key) || p.Version <= 0 {
		return nil, core.Bad("缺少请求编号或发布版本")
	}
	if !a.limiter.Take("flow:"+r.Actor.Login, 15, time.Minute) {
		return nil, core.Fail(429, "工作流触发过于频繁")
	}
	var out flowRun
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		var f flow
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", r.Actor.ID).First(&f, r.ID()).Error; e != nil {
			return e
		}
		if f.Version != p.Version || !f.Enabled {
			return core.Conflict
		}
		return a.submitFlowValues(tx, f, "manual", p.Key, r.RID, &out, p.Inputs)
	})
	return out, err
}

// An inbound trigger may enqueue the current publication only. Never accept
// user identity, questions, data-source parameters, destinations or callbacks.
func (a *App) triggerFlow(r *request) (any, error) {
	if !a.limiter.Take("flow-ip:"+r.ClientIP(), 100, time.Minute) {
		return nil, core.Fail(429, "触发过于频繁")
	}
	token, ok := strings.CutPrefix(r.GetHeader("Authorization"), "Bearer ")
	if !ok || len(token) < 26 || len(token) > 128 {
		return nil, core.Denied
	}
	var p struct {
		EventID string `json:"eventId"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !jobID.MatchString(p.EventID) {
		return nil, core.Bad("事件编号须为 16 至 64 位英文、数字、横线或下划线")
	}
	var out flowRun
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		var f flow
		e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&f, r.ID()).Error
		if e != nil || !f.Enabled || subtle.ConstantTimeCompare([]byte(f.HookHash), []byte(tokenHash(token))) != 1 {
			return core.Denied
		}
		if !a.limiter.Take(fmt.Sprintf("flow-hook:%d", f.ID), 10, time.Minute) {
			return core.Fail(429, "触发过于频繁")
		}
		return a.submitFlow(tx, f, "hook", p.EventID, r.RID, &out)
	})
	return obj{"accepted": true, "id": out.ID}, err
}

func flowUser(tx *gorm.DB, id, revision int64) (core.Actor, error) {
	var u store.User
	if e := tx.Omit("Password").First(&u, id).Error; e != nil {
		return core.Actor{}, e
	}
	if revision != 0 && revision != u.Revision {
		return core.Actor{}, core.Denied
	}
	if e := access.Resolve(tx, &u.Actor); e != nil {
		return core.Actor{}, e
	}
	return u.Actor, nil
}
func maySendTo(owner, recipient core.Actor) bool {
	return owner.ID != recipient.ID && recipient.Can("ai:flow:receive") && (owner.Admin() || (!recipient.Admin() && owner.Dept == recipient.Dept))
}
func flowActions(u core.Actor, s workflow.Spec, action string) error {
	actions := []string{"ai:flow:" + action}
	if len(s.Recipients) > 0 {
		actions = append(actions, "ai:flow:send")
	}
	if s.Schedule != nil {
		actions = append(actions, "ai:flow:schedule")
	}
	for _, n := range s.Nodes {
		if n.Kind != "agent" && n.Kind != "write_memory" {
			continue
		}
		if n.Kind == "write_memory" && !agentAllowed(u, n.AgentID, "ai:agent:memory") {
			return core.Denied
		}
		for _, code := range actions {
			if !agentAllowed(u, n.AgentID, code) {
				return core.Denied
			}
		}
	}
	return nil
}
func flowIdentity(u core.Actor, id int64, receive bool) (core.Actor, error) {
	code := "ai:flow:run"
	if receive {
		code = "ai:flow:receive"
	}
	if !agentAllowed(u, id, code) {
		return u, core.Denied
	}
	grants := []core.Grant{}
	for _, g := range u.Access.Grants {
		if g.Has(code) && g.Has("ai:agent:run") && (g.Agents == nil || slices.Contains(g.Agents, id)) {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 {
		return u, core.Denied
	}
	var e error
	u.Access, e = access.Compile(grants, u.Access.Limits)
	return u, e
}
func flowStamp(d AgentRun) string {
	return tokenHash(core.JSON([]any{d.AgentID, d.AgentRevision, d.SkillID, d.SkillRevision, d.ModelRevision, d.ProviderVersion, d.ExecutionInput, d.Kind, idValue(d.SourceID)}))
}
func (a *App) flowJobs(tx *gorm.DB, u core.Actor, v *publication, receive, building bool) ([]AgentRun, error) {
	jobs := []AgentRun{}
	values, err := v.Spec.Bind(v.parameters)
	if err != nil {
		return nil, err
	}
	v.parameters = values
	for _, n := range v.Spec.Nodes {
		if n.Kind == "write_memory" {
			var count int64
			if e := tx.Model(&assistant{}).Where("id=? AND active", n.AgentID).Count(&count).Error; e != nil {
				return nil, e
			}
			if count != 1 || !agentAllowed(u, n.AgentID, "ai:agent:memory") {
				return nil, core.Denied
			}
		}
		if n.Kind != "agent" {
			continue
		}
		actor, e := flowIdentity(u, n.AgentID, receive)
		if e != nil {
			return nil, e
		}
		q, e := n.Task(values)
		if e != nil {
			return nil, e
		}
		var d AgentRun
		if e := a.prepareRun(tx, actor, n.AgentID, "", runInput{Question: q, SkillID: n.SkillID, SourceID: n.SourceID}, &d); e != nil {
			return nil, e
		}
		if d.Kind == "tool" || d.State == "pending" {
			return nil, core.Bad("需单独审批或调用工具的员工请在数字员工页逐次发起")
		}
		if d.Kind == "data" && n.SourceID == nil {
			return nil, core.Bad("问数步骤需要明确指定数据源")
		}
		if d.Kind == "chat" && len(v.Spec.Recipients) > 0 {
			return nil, core.Bad("站内投递仅支持指标问数与知识检索")
		}
		if n.Follow && d.Kind != "chat" && d.Kind != "data" {
			return nil, core.Bad("仅文本对话和问数步骤支持延续上下文")
		}
		stamp := stampTask(d, n)
		if building {
			v.Stamps[n.Key] = stamp
		} else if v.Stamps[n.Key] != stamp {
			return nil, core.Fail(409, "员工、技能或模型配置已变更，请重新发布工作流")
		}
		d.FlowStep = n.Key
		d.FlowWait = true
		d.FlowReceive = receive
		jobs = append(jobs, d)
	}
	return jobs, nil
}

func (a *App) submitFlow(tx *gorm.DB, f flow, kind, key, rid string, out *flowRun) error {
	return a.submitFlowValues(tx, f, kind, key, rid, out, nil)
}
func (a *App) submitFlowValues(tx *gorm.DB, f flow, kind, key, rid string, out *flowRun, inputs map[string]string) error {
	v, e := published(tx, f.ID, f.Version)
	if e != nil {
		return e
	}
	owner, e := flowUser(tx, f.OwnerID, v.UserRevision)
	if e != nil {
		return e
	}
	if e := flowActions(owner, v.Spec, "run"); e != nil {
		return e
	}
	if (kind == "hook" || kind == "schedule") && flowActions(owner, v.Spec, kind) != nil {
		return core.Denied
	}
	values, e := v.Spec.Bind(inputs)
	if e != nil {
		return e
	}
	v.parameters = values
	key = kind + "-" + key
	e = tx.Where("flow_id=? AND run_key=?", f.ID, key).First(out).Error
	if e == nil {
		if out.Version != v.Version || out.UserRevision != owner.Revision || out.Arguments != core.JSON(values) {
			return core.Conflict
		}
		return nil
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return e
	}
	jobs, e := a.flowJobs(tx, owner, &v, false, false)
	if e != nil {
		return e
	}
	return createFlowRun(tx, owner, v, nil, jobs, kind, key, rid, out)
}
