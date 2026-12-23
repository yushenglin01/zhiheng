package server

import (
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/goals"
)

type intervention struct {
	ProposalID int64        `json:"proposalId"`
	Runtime    string       `json:"runtime"`
	Budget     *goalBudget  `json:"budget"`
	Check      *goals.Check `json:"check"`
	Revision   int64        `json:"revision"`
	Action     string       `json:"action"`
	Step       int          `json:"step"`
	Message    string       `json:"message"`
	SourceID   *int64       `json:"sourceId"`
	AgentID    int64        `json:"agentId"`
	Rounds     int          `json:"rounds"`
	Tasks      []workOrder  `json:"tasks"`
}

func (a *App) boardAction(kind string) endpoint {
	return func(r *request) (any, error) {
		var p intervention
		if e := r.BindJSON(&p); e != nil {
			return nil, e
		}
		if p.Message != "" && !core.Text(p.Message, 500) || p.SourceID != nil && *p.SourceID < 1 {
			return nil, core.Bad("请输入 500 字内的意见和有效的数据源")
		}
		var b board
		var stopped []int64
		err := r.manage(func(tx *gorm.DB) error {
			if e := ownBoards(tx, r.Actor, kind).Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, r.ID()).Error; e != nil {
				return e
			}
			if b.Revision != p.Revision || time.Now().After(b.ExpiresAt) || slices.Contains([]string{"denied", "expired", "cancelled"}, b.State) {
				return core.Conflict
			}
			if !b.allows(r.Actor) {
				return core.Denied
			}
			if b.State == "completed" && p.Action != "follow" && p.Action != "note" && p.Action != "reply" {
				return core.Conflict
			}
			var s *workStep
			if p.Step > 0 && p.Step <= len(b.Steps) {
				s = &b.Steps[p.Step-1]
			}
			if b.Planning != nil && b.Planning.Crew != nil && s != nil && s.PlanRole != "" {
				// Never substitute a specialist for a control/approval step or
				// replace an already validated tool invocation.
				if p.Action == "reassign" || crewControl(s.PlanRole) && (p.Action == "feedback" || p.Action == "reply") {
					return core.Denied
				}
			}
			switch p.Action {
			case "stop", "feedback", "reply":
				if err := a.interveneStep(tx, r.Actor, &b, p, s, &stopped); err != nil {
					return err
				}
			case "runtime":
				if e := a.swapPlanner(tx, &b, r.Actor, p.Runtime); e != nil {
					return e
				}
			case "input", "budget", "amend":
				if e := b.goalAction(tx, r.Actor, p, s); e != nil {
					return e
				}
			case "cancel":
				return endBoard(tx, &b, "cancelled", "发起人已取消", &stopped)
			case "pause":
				if b.State == "paused" {
					return core.Conflict
				}
				b.State = "paused"
			case "resume":
				if b.State != "paused" {
					return core.Conflict
				}
				b.State = "working"
				b.Issue = ""
				if b.Planning != nil && b.Planning.Crew != nil {
					b.Planning.Repairs = 0
				}
			case "note":
				if p.Message == "" {
					return core.Bad("请填写反馈")
				}
			case "appendCheck":
				if err := a.appendChatCheck(tx, r.Actor, &b, p.ProposalID); err != nil {
					return err
				}
			case "finish":
				if p.ProposalID > 0 {
					if _, _, err := a.linkedProposal(tx, r.Actor, b, p.ProposalID, "requestCompletion"); err != nil {
						return err
					}
					b.Policy.Commands = append(b.Policy.Commands, p.ProposalID)
				}
				if b.Kind != "goal" || b.Policy == nil || b.ParentRunID == nil || b.State != "inspect" || len(b.Steps) == 0 {
					return core.Conflict
				}
				last := &b.Steps[len(b.Steps)-1]
				if last.State != "inspect" || p.Step != len(b.Steps) {
					return core.Conflict
				}
				if err := b.goalConsent(tx, p.Step, last, true); err != nil {
					return err
				}
				last.State = "accepted"
			case "accept":
				if s == nil || s.State != "inspect" {
					return core.Conflict
				}
				if e := b.goalConsent(tx, p.Step, s, true); e != nil {
					return e
				}
				s.State = "accepted"
			case "retry", "reassign":
				if s == nil || s.State != "blocked" && s.State != "inspect" && (p.Action != "reassign" || s.State != "waiting") {
					return core.Conflict
				}
				if len(s.Past) >= 4 || p.Message == "" {
					return core.Bad("请填写改派或重试依据，每项最多重试 4 次")
				}
				if p.Action == "reassign" {
					if kind != "team" {
						return core.Denied
					}
					t, e := activeTeam(tx, r.Actor, idValue(b.TeamID), b.TeamRevision)
					if e != nil {
						return e
					}
					m := t.Config.member(p.AgentID)
					if m.AgentID < 1 || t.Config.Coordinator && p.AgentID == t.Config.LeadID && m.Kind != "chat" {
						return core.Denied
					}
					s.Task.AgentID = m.AgentID
					s.Task.SkillID = m.SkillID
					s.Task.SourceID = nil
					if m.Kind == "data" {
						s.Task.SourceID = p.SourceID
					}
					if m.Kind != "chat" {
						s.Task.Consult = false
					}
					s.Task.Arguments = nil
				}
				if e := b.goalConsent(tx, p.Step, s, false); e != nil {
					return e
				}
				if s.JobID > 0 {
					s.Past = append(s.Past, s.JobID)
				}
				if b.Planning == nil || b.Planning.Crew != nil && s.Kind == "chat" {
					s.Stamp = ""
				}
				s.State = "waiting"
				s.Issue = ""
				s.JobID = 0
				s.Feedback = p.Message
				if _, e := a.stageAssignment(tx, r.Actor, &b, s); e != nil {
					return e
				}
			case "follow":
				if kind != "team" || b.State != "completed" {
					return core.Conflict
				}
				if e := teamFollowup(a, tx, r.Actor, &b, p); e != nil {
					return e
				}
			default:
				return core.Bad("未知任务操作")
			}
			if p.Action != "follow" && p.Action != "runtime" {
				note := p.Message
				if p.Action == "input" {
					note = "已接收补充输入，将在派工时使用"
				}
				if p.Action == "budget" {
					note = "已调整运行预算"
				}
				if p.Action == "amend" {
					note = "已更新验收条件"
				}
				b.record(p.Step, r.Actor.Name, p.Action, note)
			}
			if b.State != "completed" {
				now := time.Now()
				b.NextAt = &now
				if b.State != "paused" {
					b.State = "working"
				}
			}
			b.Revision++
			if e := tx.Save(&b).Error; e != nil {
				return e
			}
			return r.Audit(tx, "ai."+kind+"."+p.Action, fmt.Sprintf("#%d · %d", b.ID, p.Step))
		})
		if err == nil {
			for _, id := range stopped {
				a.abortRun(id)
			}
		}
		return b, err
	}
}
