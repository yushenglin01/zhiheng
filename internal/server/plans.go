package server

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"slices"
	"time"
	"zhiheng/internal/core"
)

func (a *App) planRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai/plans")
	g.GET("", a.wrap("ai:plan:view", a.listBoards("plan")))
	g.GET("/options", a.wrap("ai:plan:run", func(r *request) (any, error) { return a.employeeChoices(r, "ai:plan:run") }))
	g.GET("/overview", a.wrap("ai:plan:inspect", a.spaceBoards))
	g.GET("/runtimes", a.wrap("ai:plan:view", a.planRuntimes))
	g.GET("/:id", a.wrap("ai:plan:view", a.readBoard("plan")))
	g.POST("", a.wrap("ai:plan:run", a.newPlan))
	g.POST("/:id/action", a.wrap("ai:plan:run", a.boardAction("plan")))
}
func (a *App) planRuntimes(r *request) (any, error) {
	out := []obj{}
	for _, k := range a.planners.Names() {
		e, _ := a.planners.Lookup(k)
		if e.NeedsModel() && !r.Actor.Can("ai:plan:discuss") {
			continue
		}
		out = append(out, obj{"name": k, "model": e.NeedsModel()})
	}
	return out, nil
}

type planChoice struct {
	Groups   []string  `json:"groups,omitempty"`
	Task     workOrder `json:"task"`
	Required bool      `json:"required"`
	Fallback bool      `json:"fallback"`
	Keywords []string  `json:"keywords"`
}
type planBinding struct {
	planChoice
	Kind  string `json:"kind"`
	Agent string `json:"agent"`
	Stamp string `json:"stamp"`
}
type planLead struct {
	AgentID int64 `json:"agentId"`
	SkillID int64 `json:"skillId"`
}
type planRequest struct {
	ParentRunID *int64       `json:"parentRunId,omitempty"`
	Key         string       `json:"key"`
	Title       string       `json:"title"`
	Goal        string       `json:"goal"`
	Criteria    string       `json:"criteria"`
	Limits      string       `json:"limits"`
	Runtime     string       `json:"runtime"`
	Mode        string       `json:"mode"`
	MaxActions  int          `json:"maxActions"`
	Lead        *planLead    `json:"lead"`
	Share       bool         `json:"share"`
	Review      bool         `json:"review"`
	Inspect     bool         `json:"inspect"`
	Summarize   bool         `json:"summarize"`
	Options     []planChoice `json:"options"`
}
type planConfig struct {
	Crew       *crewPolicy   `json:"crew,omitempty"`
	Runtime    string        `json:"runtime"`
	Mode       string        `json:"mode"`
	Phase      string        `json:"phase"`
	MaxActions int           `json:"maxActions"`
	Lead       *planLead     `json:"lead,omitempty"`
	LeadStamp  string        `json:"leadStamp,omitempty"`
	Review     bool          `json:"review"`
	Summarize  bool          `json:"summarize"`
	Options    []planBinding `json:"options"`
	Round      int           `json:"round"`
	Decisions  int           `json:"decisions"`
	Repairs    int           `json:"repairs"`
}

func (p planRequest) valid() error {
	if !jobID.MatchString(p.Key) || !core.Text(p.Title, 64) || !core.Text(p.Goal, 600) || p.Criteria != "" && !core.Text(p.Criteria, 320) || p.Limits != "" && !core.Text(p.Limits, 320) || p.Mode != "react" && p.Mode != "plan" || len(p.Options) == 0 || len(p.Options) > 8 || p.MaxActions < 1 || p.MaxActions > requestCapacity(p.Options) {
		return core.Bad("请填写目标、规划方式和 1 至 8 项候选任务，预算不能超过候选数")
	}
	if p.Lead != nil && (p.Lead.AgentID <= 0 || p.Lead.SkillID <= 0 || !p.Share) || p.Summarize && p.Lead == nil || p.Share && p.Lead == nil {
		return core.Bad("请指定规划员工并同意按权限读取已完成任务摘要")
	}
	mandatory := 0
	available := 0
	for _, v := range p.Options {
		if len(v.Groups) > 3 || len(v.Groups) > 0 && !unique(v.Groups) {
			return core.Bad("最多允许三个不同的后续分组")
		}
		if v.Task.Consult || len(v.Task.Needs) > 0 || v.Fallback && v.Required || len(v.Keywords) > 6 {
			return core.Bad("依赖由运行时确定，备用任务不能设为必选")
		}
		if err := v.Task.valid(0); err != nil {
			return err
		}
		if v.Required {
			mandatory++
		}
		if !v.Fallback {
			available++
		}
		for j, word := range v.Keywords {
			if !core.Text(word, 24) || slices.Contains(v.Keywords[:j], word) {
				return core.Bad("请输入不重复的关键词，每个不超过 24 字")
			}
		}
	}
	if available == 0 || mandatory > p.MaxActions {
		return core.Bad("至少保留一项普通候选，且预算必须覆盖必选任务")
	}
	return nil
}
func (b board) planAccess(u core.Actor) bool {
	p := b.Planning
	if p == nil {
		return b.Kind != "plan"
	}
	if p.Crew != nil {
		return b.Kind == "team" && b.TeamID != nil && b.Share && p.Runtime == "crew" &&
			p.MaxActions == crewMaxActions && p.Lead != nil && p.Crew.allowed(u)
	}
	if b.Kind != "plan" || len(p.Options) == 0 || len(p.Options) > 8 || p.MaxActions < 1 || p.MaxActions > bindingCapacity(p.Options) {
		return false
	}
	check := func(id int64) bool {
		return agentAllowed(u, id, b.code()) && (!b.Share || agentAllowed(u, id, "ai:plan:discuss"))
	}
	for _, o := range p.Options {
		if !check(o.Task.AgentID) {
			return false
		}
	}
	return p.Lead == nil || b.Share && check(p.Lead.AgentID)
}
func (a *App) newPlan(r *request) (any, error) {
	var req planRequest
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if e := req.valid(); e != nil {
		return nil, e
	}
	runtime, ok := a.planners.Lookup(req.Runtime)
	if !ok || runtime.NeedsModel() && (!req.Share || req.Lead == nil) {
		return nil, core.Bad("该运行时不可用或缺少文本规划员工")
	}
	if req.Share && !r.Actor.Can("ai:plan:discuss") {
		return nil, core.Denied
	}
	now := time.Now()
	p := &planConfig{Mode: req.Mode, Runtime: req.Runtime, Phase: "choose", Review: req.Review, Summarize: req.Summarize, MaxActions: req.MaxActions, Lead: req.Lead}
	b := board{ParentRunID: req.ParentRunID, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, Kind: "plan", Title: req.Title, Goal: req.Goal, Criteria: req.Criteria, Limits: req.Limits, PublicKey: req.Key, Fingerprint: tokenHash(core.JSON(req)), Share: req.Share, Inspect: req.Inspect, Planning: p, State: "working", Steps: []workStep{}, RequestID: r.RID, Revision: 1, NextAt: &now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	e := r.manage(func(tx *gorm.DB) error {
		var old board
		e := tx.Where("kind='plan' AND public_key=? AND owner_id=?", req.Key, r.Actor.ID).First(&old).Error
		if e == nil {
			if old.Fingerprint != b.Fingerprint || !old.allows(r.Actor) {
				return core.Conflict
			}
			b = old
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		fingerprints := map[string]bool{}
		for _, x := range req.Options {
			s := workStep{Task: x.Task}
			d, e := a.stageAssignment(tx, r.Actor, &b, &s)
			if e != nil {
				return e
			}
			if e := a.allowGroups(tx, r.Actor, d, x.Groups); e != nil {
				return e
			}
			if fingerprints[s.Stamp] {
				return core.Bad("相同的员工、技能、问题及参数不能重复作为候选")
			}
			fingerprints[s.Stamp] = true
			p.Options = append(p.Options, planBinding{planChoice: x, Kind: d.Kind, Agent: d.AgentName, Stamp: s.Stamp})
		}
		if !b.allows(r.Actor) {
			return core.Denied
		}
		if p.Lead != nil {
			probe := workStep{Task: workOrder{AgentID: p.Lead.AgentID, SkillID: p.Lead.SkillID, Question: "选择下一项任务", Title: "规划"}}
			d, e := a.stageAssignment(tx, r.Actor, &b, &probe)
			if e != nil {
				return e
			}
			if d.Kind != "chat" {
				return core.Bad("规划员工必须绑定可用的文本对话技能")
			}
			p.LeadStamp = triggerStamp(d)
		}
		b.record(0, r.Actor.Name, "start", fmt.Sprintf("已固定 %d 项候选，执行上限 %d 项", len(p.Options), p.MaxActions))
		return a.newBoard(tx, r, &b)
	})
	return b, e
}
func (a *App) swapPlanner(tx *gorm.DB, b *board, u core.Actor, rt string) error {
	p := b.Planning
	if b.Kind != "plan" || p == nil || b.State != "paused" || p.Runtime == rt || p.Phase == "summary" || p.Phase == "finished" || slices.ContainsFunc(b.Steps, func(s workStep) bool {
		return s.State == "queued" || s.State == "running" || s.State == "pending" || s.State == "inspect" || s.State == "blocked"
	}) {
		return core.Conflict
	}
	engine, ok := a.planners.Lookup(rt)
	if !ok || engine.NeedsModel() && (!b.Share || p.Lead == nil || !u.Can("ai:plan:discuss")) {
		return core.Bad("请仅切换到已授权的运行时")
	}
	// Reviewed but unissued proposals may be discarded; executed work is immutable.
	for len(b.Steps) > 0 && b.Steps[len(b.Steps)-1].State == "waiting" && b.Steps[len(b.Steps)-1].JobID == 0 && len(b.Steps[len(b.Steps)-1].Past) == 0 {
		b.Steps = b.Steps[:len(b.Steps)-1]
	}
	if slices.ContainsFunc(b.Steps, func(s workStep) bool { return s.State != "accepted" }) {
		return core.Conflict
	}
	from := p.Runtime
	p.Runtime = rt
	p.Phase = "choose"
	p.Repairs = 0
	b.Issue = "已保留完成记录，继续派工后将按新运行时选择剩余任务"
	b.record(0, u.Name, "changed", from+" → "+rt)
	return nil
}
