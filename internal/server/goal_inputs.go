package server

import (
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/goals"
)

type inputBatch struct {
	Key        string   `json:"key"`
	Items      []string `json:"items"`
	WorkerStep int      `json:"workerStep"`
	Slot       string   `json:"slot"`
}

// A batch reserves consecutive future input slots. Both reservations and
// assignments live on the same locked board. A retry returns the existing
// batch even when the scheduler has already advanced the board revision.
func (a *App) queueGoalInputs(r *request) (any, error) {
	var p inputBatch
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !jobID.MatchString(p.Key) || len(p.Items) < 1 || len(p.Items) > 8 || p.WorkerStep < 0 || p.WorkerStep == 0 && p.Slot != "" {
		return nil, core.Bad("每次追加 1 至 8 项，产物只能用于授权的后续对话")
	}
	for _, text := range p.Items {
		if !core.Text(text, 500) {
			return nil, core.Bad("每条输入为 1 至 500 字的单行内容")
		}
	}
	var b board
	err := r.manage(func(tx *gorm.DB) error {
		if e := ownBoards(tx, r.Actor, "goal").Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, r.ID()).Error; e != nil {
			return e
		}
		if !b.allows(r.Actor) || b.Policy == nil {
			return core.Denied
		}
		hash := tokenHash(core.JSON(p))
		for _, v := range b.Policy.Inputs {
			if v.Key == p.Key {
				if v.Hash != hash {
					return core.Conflict
				}
				return nil
			}
		}
		if b.NextAt == nil || time.Now().After(b.ExpiresAt) {
			return core.Conflict
		}
		steps := []int{}
		if p.WorkerStep == 0 {
			for i, s := range b.Steps {
				if s.State == "waiting" && s.Kind != "tool" && b.supplied(i+1) == nil && strings.Contains(s.Task.Question, "{{input}}") {
					steps = append(steps, i+1)
				}
			}
			if len(steps) < len(p.Items) {
				return core.Bad("可用的待输入步骤不足，请减少条数或选择文本员工新增后续步骤")
			}
		} else {
			if !b.Share || p.WorkerStep > len(b.Steps) || len(b.Steps)+len(p.Items) > 48 {
				return core.Denied
			}
			base := b.Steps[p.WorkerStep-1]
			if base.Kind != "chat" || !agentAllowed(r.Actor, base.Task.AgentID, "ai:goal:discuss") {
				return core.Denied
			}
			slot := 0
			if p.Slot != "" {
				for i, c := range b.Policy.Checks {
					if c.Slot == p.Slot && b.Steps[i].State == "accepted" {
						slot = i + 1
					}
				}
				if slot == 0 {
					return core.Bad("请选择已验收且仍有权访问的产物")
				}
				if _, _, e := a.boardAnswer(r.Ctx(), tx, r.Actor, b.ID, b.Steps[slot-1].JobID); e != nil {
					return e
				}
			}
			for range p.Items {
				prev := len(b.Steps)
				deps := []int{prev}
				if slot > 0 && slot != prev {
					deps = append(deps, slot)
				}
				task := workOrder{AgentID: base.Task.AgentID, SkillID: base.Task.SkillID, Question: "结合已验收的前序产物继续完成：{{input}}", Title: fmt.Sprintf("后续要求 %d", prev+1), Needs: deps, Consult: true}
				b.Policy.Checks = append(b.Policy.Checks, goals.Check{Kind: "answer", Revision: 1})
				if e := a.addSteps(tx, r.Actor, &b, []workOrder{task}); e != nil {
					return e
				}
				steps = append(steps, prev+1)
			}
		}
		now := time.Now()
		for i, text := range p.Items {
			n := steps[i]
			b.Policy.Inputs = append(b.Policy.Inputs, goalInput{Step: n, Text: text, At: now, Key: p.Key, Hash: hash, Slot: p.Slot})
			s := &b.Steps[n-1]
			s.Supplied = text
			if _, e := a.stageAssignment(tx, r.Actor, &b, s); e != nil {
				return e
			}
			b.record(n, r.Actor.Name, "input", "输入已排队，派工后记录消费编号")
		}
		b.Revision++
		if b.State == "needs_input" {
			b.State = "working"
			b.NextAt = &now
		}
		if e := tx.Save(&b).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.goal.enqueue", fmt.Sprintf("#%d · %d 条", b.ID, len(p.Items)))
	})
	return b, err
}
