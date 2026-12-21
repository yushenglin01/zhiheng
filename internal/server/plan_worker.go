package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"zhiheng/internal/core"
	"zhiheng/internal/planning"
)

func (b *board) holdPlan(issue string) {
	b.State = "paused"
	b.Issue = issue
	b.record(0, "规划器", "paused", issue)
}
func (b board) observePlan(tx *gorm.DB) (planning.Snapshot, []int, error) {
	p := b.Planning
	snap := planning.Snapshot{Mode: p.Mode, Goal: b.Goal, Remaining: p.MaxActions}
	refs := []int{}
	for i, o := range p.Options {
		snap.Options = append(snap.Options, planning.Option{Number: i + 1, Label: o.Task.Title, Kind: o.Kind, Required: o.Required, Keywords: o.Keywords, Fallback: o.Fallback})
	}
	for i, s := range b.Steps {
		if s.PlanRole != "action" || s.State != "accepted" {
			continue
		}
		var d AgentRun
		if e := tx.Select("kind,output").Where("board_id=? AND id=? AND state='succeeded'", b.ID, s.JobID).First(&d).Error; e != nil {
			return snap, nil, e
		}
		var out aiAnswer
		if json.Unmarshal([]byte(d.Output), &out) != nil {
			return snap, nil, core.Conflict
		}
		ok := strings.TrimSpace(out.Text) != ""
		if d.Kind == "knowledge" {
			ok = out.Evidence != nil && len(out.Evidence.Items) > 0
		}
		if d.Kind == "data" {
			ok = out.Result != nil && len(out.Result.Total) > 0
			o := &snap.Options[s.Option-1]
			o.Refine = nil
			if ok && s.Drill == nil && len(p.Options[s.Option-1].Groups) > 0 {
				o.Refine = refinement(*out.Result, p.Options[s.Option-1].Groups)
				o.Required = false
			}
		}
		snap.Seen = append(snap.Seen, planning.Observation{Option: s.Option, Evidence: ok})
		refs = append(refs, i+1)
		snap.Remaining--
	}
	return snap, refs, nil
}

func (a *App) leadStep(tx *gorm.DB, u core.Actor, b *board, refs []int, purpose, question string) error {
	p := b.Planning
	if p.Lead == nil || !b.Share || len(refs) > 8 || len(b.Steps) >= 48 {
		return core.Denied
	}
	title := "汇总已核实的结果"
	if purpose == "decision" {
		title = fmt.Sprintf("规划第 %d 轮", p.Round+1)
	}
	step := workStep{PlanRole: purpose, Round: p.Round + 1, State: "waiting", Task: workOrder{AgentID: p.Lead.AgentID, SkillID: p.Lead.SkillID, Title: title, Question: question, Needs: refs, Consult: len(refs) > 0}}
	if _, e := a.stageAssignment(tx, u, b, &step); e != nil {
		return e
	}
	b.Steps = append(b.Steps, step)
	p.Phase = purpose
	if purpose == "decision" {
		p.Decisions++
	}
	b.record(len(b.Steps), step.Agent, purpose, title)
	return nil
}
func (a *App) chooseWithModel(tx *gorm.DB, u core.Actor, b *board, snap planning.Snapshot, refs []int) error {
	p := b.Planning
	if p.Decisions >= bindingCapacity(p.Options)*2+2 {
		b.holdPlan("达到规划决策次数上限，可切换到本地规则或取消")
		return nil
	}
	opts := snap.Available()
	for i := range opts {
		opts[i].Keywords = nil
	}
	question := "自主规划选择 " + core.JSON(obj{"mode": snap.Mode, "options": opts, "seen": snap.Seen, "remaining": snap.Remaining})
	if p.Repairs > 0 {
		question += " 上一次回答校验未通过，只返回合法的候选编号。"
	}
	return a.leadStep(tx, u, b, refs, "decision", question)
}
func (a *App) issuePlan(tx *gorm.DB, u core.Actor, b *board, d planning.Decision, refs []int) error {
	p := b.Planning
	if d.Finish {
		if p.Summarize {
			return a.leadStep(tx, u, b, refs, "summary", "汇总已核实的结果，保留指标口径与来源。证据不足时说明缺少什么，不得臆测。")
		}
		p.Phase = "finished"
		return nil
	}
	batch := []workStep{}
	ids := map[int]int{}
	for _, step := range d.Steps {
		opt := p.Options[step.Option-1]
		v := workStep{Round: p.Round + 1, PlanRole: "action", Option: step.Option, Task: opt.Task, State: "waiting", Stamp: opt.Stamp}
		if step.Drill != nil {
			v.Drill = step.Drill
			for i, prior := range b.Steps {
				if prior.PlanRole == "action" && prior.Option == step.Option && prior.State == "accepted" && prior.Drill == nil {
					v.Task.Needs = []int{i + 1}
					break
				}
			}
		}
		for _, n := range step.After {
			v.Task.Needs = append(v.Task.Needs, ids[n])
		}
		v.Task.Consult = b.Share && len(step.After) > 0 && opt.Kind == "chat"
		if err := v.Task.valid(len(b.Steps) + len(batch)); err != nil {
			return err
		}
		if _, err := a.stageAssignment(tx, u, b, &v); err != nil {
			return err
		}
		batch = append(batch, v)
		ids[step.Option] = len(b.Steps) + len(batch)
	}
	for i, v := range batch {
		if v.Drill != nil {
			b.record(len(b.Steps)+i+1, "规划器", "drill", fmt.Sprintf("依据第 %d 项结果的第 %d 行筛选，沿用指标、日期与数据版本，按 %s 细分", v.Task.Needs[0], v.Drill.Row, v.Drill.Group))
		}
	}
	b.Steps = append(b.Steps, batch...)
	p.Round++
	p.Phase = "observe"
	p.Repairs = 0
	b.record(0, "规划器", "selected", fmt.Sprintf("第 %d 轮选定 %d 项任务", p.Round, len(batch)))
	if p.Review {
		b.holdPlan("请核对候选动作及前置依赖，确认后继续派工")
	}
	return nil
}

// Called only when every previous task has closed. The planner never performs a
// model call under the board row lock. Model invocations use ordinary ai_runs.
func (a *App) advancePlan(tx *gorm.DB, u core.Actor, b *board) (bool, error) {
	p := b.Planning
	if p.Phase == "finished" || slices.ContainsFunc(b.Steps, func(s workStep) bool { return s.State != "accepted" }) {
		return false, nil
	}
	if p.Phase == "summary" {
		p.Phase = "finished"
		return true, nil
	}
	rt, ok := a.planners.Lookup(p.Runtime)
	if !ok {
		b.holdPlan("原运行时已不可用，可切换后再继续")
		return true, nil
	}
	snap, refs, e := b.observePlan(tx)
	if e != nil {
		return false, e
	}
	guard := func(err error) (bool, error) {
		if err != nil && businessFailure(err) {
			b.holdPlan("候选、数据版本或规划员工已变化，请取消后重新创建")
			return true, nil
		}
		return true, err
	}
	if snap.Remaining <= 0 || len(snap.Available()) == 0 {
		d := planning.Decision{Finish: true}
		if err := snap.Validate(d); err != nil {
			b.holdPlan(err.Error())
			return true, nil
		}
		return guard(a.issuePlan(tx, u, b, d, refs))
	}
	var raw string
	if rt.NeedsModel() {
		if p.Phase != "decision" {
			return guard(a.chooseWithModel(tx, u, b, snap, refs))
		}
		if len(b.Steps) == 0 || b.Steps[len(b.Steps)-1].PlanRole != "decision" {
			return false, core.Conflict
		}
		last := b.Steps[len(b.Steps)-1]
		var j AgentRun
		if e := tx.Where("board_id=? AND id=? AND plan_role='decision' AND state='succeeded'", b.ID, last.JobID).First(&j).Error; e != nil {
			return false, e
		}
		if _, _, err := a.authorizeRun(tx, u, j); err != nil {
			return guard(err)
		}
		var answer aiAnswer
		if json.Unmarshal([]byte(j.Output), &answer) != nil {
			return false, core.Conflict
		}
		raw = answer.Text
	}
	decision, err := rt.Propose(snap, raw)
	if err == nil {
		err = snap.Validate(decision)
	}
	if err != nil {
		detail := "规划未通过校验"
		if err == planning.ErrFormat || err == planning.ErrChoice || err == planning.ErrFinish {
			detail = err.Error()
		}
		p.Phase = "choose"
		b.record(len(b.Steps), "规划器", "invalid", detail)
		if rt.NeedsModel() && p.Repairs == 0 {
			p.Repairs = 1
			return guard(a.chooseWithModel(tx, u, b, snap, refs))
		}
		b.holdPlan(detail + "。已停止派工，可核对后切换运行时")
		return true, nil
	}
	return guard(a.issuePlan(tx, u, b, decision, refs))
}
