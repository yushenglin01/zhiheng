package server

import (
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/goals"
)

func (a *App) goalRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai/goals")
	g.GET("", a.wrap("ai:goal:view", a.listBoards("goal")))
	g.GET("/options", a.wrap("ai:goal:run", func(r *request) (any, error) { return a.employeeChoices(r, "ai:goal:run") }))
	g.GET("/:id", a.wrap("ai:goal:view", a.readBoard("goal")))
	g.GET("/:id/artifacts", a.wrap("ai:goal:view", a.goalArtifacts))
	g.POST("/:id/artifacts", a.wrap("ai:goal:run", a.editGoalArtifact))
	g.GET("/:id/attempts", a.wrap("ai:goal:view", a.goalAttempts))
	g.POST("", a.wrap("ai:goal:run", a.newGoal))
	g.POST("/:id/inputs", a.wrap("ai:goal:run", a.queueGoalInputs))
	g.POST("/from-chat", a.wrap("ai:goal:run", a.confirmGoalTool))
	g.POST("/:id/action", a.wrap("ai:goal:run", a.boardAction("goal")))
}

type goalInput struct {
	Key        string    `json:"key,omitempty"`
	Hash       string    `json:"hash,omitempty"`
	Slot       string    `json:"slot,omitempty"`
	Step       int       `json:"step"`
	Text       string    `json:"text"`
	At         time.Time `json:"at"`
	ConsumedBy int64     `json:"consumedBy,omitempty"`
}
type goalBudget struct {
	Turns    int `json:"turns"`
	Calls    int `json:"calls"`
	Cooldown int `json:"cooldown"`
	Repairs  int `json:"repairs"`
}

func (v goalBudget) valid() bool {
	return v.Turns >= 0 && v.Turns <= 240 && v.Calls >= 0 && v.Calls <= 500 && v.Cooldown >= 0 && v.Cooldown <= 86400 && v.Repairs >= 0 && v.Repairs <= 3
}

type goalPolicy struct {
	Commands   []int64       `json:"commands,omitempty"`
	Budget     goalBudget    `json:"budget"`
	Checks     []goals.Check `json:"checks"`
	Inputs     []goalInput   `json:"inputs,omitempty"`
	Used       int           `json:"used"`
	ModelCalls int           `json:"modelCalls"`
	After      *time.Time    `json:"after,omitempty"`
}
type goalAttempt struct {
	ArtifactID    *int64     `json:"artifactId,omitempty"`
	ID            int64      `json:"id"`
	BoardID       int64      `json:"boardId"`
	Step          int        `json:"step"`
	Generation    int        `json:"generation"`
	RunID         int64      `json:"runId"`
	CheckRevision int64      `json:"checkRevision"`
	Slot          string     `json:"slot"`
	State         string     `json:"state"`
	Detail        string     `json:"detail"`
	Digest        string     `json:"-"`
	CreatedAt     time.Time  `json:"createdAt"`
	EndedAt       *time.Time `json:"endedAt,omitempty"`
}

func (goalAttempt) TableName() string { return "ai_goal_attempts" }

type goalRequest struct {
	ParentRunID *int64        `json:"parentRunId,omitempty"`
	Key         string        `json:"key"`
	Title       string        `json:"title"`
	Goal        string        `json:"goal"`
	Criteria    string        `json:"criteria"`
	Limits      string        `json:"limits"`
	Days        int           `json:"days"`
	Share       bool          `json:"share"`
	Inspect     bool          `json:"inspect"`
	Budget      goalBudget    `json:"budget"`
	Checks      []goals.Check `json:"checks"`
	Tasks       []workOrder   `json:"tasks"`
}

func (a *App) newGoal(r *request) (any, error) {
	var p goalRequest
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return a.createGoal(r, p)
}
func (a *App) createGoal(r *request, p goalRequest) (any, error) {
	if p.Days == 0 {
		p.Days = 7
	}
	if !jobID.MatchString(p.Key) || !core.Text(p.Title, 64) || !core.Text(p.Goal, 1000) || p.Criteria != "" && !core.Text(p.Criteria, 500) || p.Limits != "" && !core.Text(p.Limits, 500) || !p.Budget.valid() || p.Days < 1 || p.Days > 90 || len(p.Tasks) == 0 || len(p.Tasks) > 48 || len(p.Checks) != len(p.Tasks) {
		return nil, core.Bad("请核对持续目标、计划、预算和有效期，每项任务需要一项验收标准")
	}
	stamp := tokenHash(core.JSON(p))
	slots := map[string]bool{}
	for i, t := range p.Tasks {
		c := &p.Checks[i]
		if e := c.Valid(); e != nil {
			return nil, e
		}
		c.Revision = 1
		if c.Slot != "" {
			if slots[c.Slot] {
				return nil, core.Bad("产物槽位不能重复")
			}
			slots[c.Slot] = true
		}
		if p.Share && !agentAllowed(r.Actor, t.AgentID, "ai:goal:discuss") {
			return nil, core.Denied
		}
		if strings.Count(t.Question, "{{input}}") > 1 {
			return nil, core.Bad("每个步骤最多使用一个待补充输入")
		}
		if i > 0 && !slices.Contains(t.Needs, i) {
			if len(t.Needs) >= 8 {
				return nil, core.Bad("连续目标需要等待前一项，请减少其他依赖")
			}
			p.Tasks[i].Needs = append(t.Needs, i)
		}
	}
	var b board
	err := r.manage(func(tx *gorm.DB) error {
		e := tx.Where("owner_id=? AND kind='goal' AND public_key=?", r.Actor.ID, p.Key).First(&b).Error
		if e == nil {
			if b.Fingerprint != stamp || !b.allows(r.Actor) {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		now := time.Now()
		b = board{ParentRunID: p.ParentRunID, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, Kind: "goal", Policy: &goalPolicy{Budget: p.Budget, Checks: p.Checks}, Title: p.Title, Goal: p.Goal, Limits: p.Limits, Criteria: p.Criteria, PublicKey: p.Key, Fingerprint: stamp, Share: p.Share, Inspect: p.Inspect, Revision: 1, State: "working", NextAt: &now, ExpiresAt: now.Add(time.Duration(p.Days) * 24 * time.Hour), RequestID: r.RID}
		if e = a.addSteps(tx, r.Actor, &b, p.Tasks); e != nil {
			return e
		}
		b.record(0, r.Actor.Name, "start", fmt.Sprintf("设定 %d 项验收要求", len(p.Tasks)))
		return a.newBoard(tx, r, &b)
	})
	return b, err
}
func (a *App) goalAttempts(r *request) (any, error) {
	var b board
	if e := ownBoards(r.DB, r.Actor, "goal").First(&b, r.ID()).Error; e != nil {
		return nil, e
	}
	if !b.allows(r.Actor) {
		return nil, core.Denied
	}
	out := []goalAttempt{}
	if e := r.DB.Where("board_id=?", b.ID).Order("id DESC").Find(&out).Error; e != nil {
		return nil, e
	}
	return out, nil
}
func (b *board) supplied(step int) *goalInput {
	if b.Policy == nil {
		return nil
	}
	for i, v := range b.Policy.Inputs {
		if v.Step == step {
			return &b.Policy.Inputs[i]
		}
	}
	return nil
}
func (b *board) goalAction(tx *gorm.DB, u core.Actor, p intervention, s *workStep) error {
	if b.Kind != "goal" || b.Policy == nil {
		return core.Denied
	}
	g := b.Policy
	switch p.Action {
	case "input":
		if s == nil || s.State != "waiting" || p.Message == "" || b.supplied(p.Step) != nil || !strings.Contains(s.Task.Question, "{{input}}") {
			return core.Conflict
		}
		g.Inputs = append(g.Inputs, goalInput{Step: p.Step, Text: p.Message, At: time.Now()})
		s.Supplied = p.Message
	case "budget":
		if p.Budget == nil || !p.Budget.valid() {
			return core.Bad("请核实运行预算")
		}
		g.Budget = *p.Budget
		if b.State == "paused" {
			b.Issue = "预算已更新，确认后继续派工"
		}
	case "amend":
		if s == nil || s.State != "waiting" && s.State != "blocked" || p.Check == nil {
			return core.Conflict
		}
		if e := p.Check.Valid(); e != nil {
			return e
		}
		for i, c := range g.Checks {
			if i != p.Step-1 && c.Slot != "" && c.Slot == p.Check.Slot {
				return core.Bad("产物槽位不能重复")
			}
		}
		p.Check.Revision = g.Checks[p.Step-1].Revision + 1
		g.Checks[p.Step-1] = *p.Check
		s.Hint = p.Check.Hint()
		s.Stamp = ""
	default:
		return core.Bad("无效操作")
	}
	return nil
}
func goalCalls(tx *gorm.DB, id int64) (int, error) {
	var n int64
	e := tx.Table("ai_usage a").Joins("JOIN ai_runs j ON a.run_id=j.id").Where("j.board_id=?", id).Count(&n).Error
	return int(n), e
}
func reserveGoalCall(tx *gorm.DB, d AgentRun) error {
	if d.Delegation != "ai:goal:run" {
		return nil
	}
	var b board
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,policy,state").First(&b, idValue(d.BoardID)).Error; e != nil {
		return e
	}
	if b.Policy == nil || b.State != "working" && b.State != "paused" {
		return core.Denied
	}
	cap := b.Policy.Budget.Calls
	if cap > 0 {
		used, e := goalCalls(tx, b.ID)
		if e != nil {
			return e
		}
		if used >= cap {
			return core.Fail(429, "持续目标已达到模型调用预算")
		}
	}
	return nil
}
