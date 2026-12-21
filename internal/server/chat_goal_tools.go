package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strings"
	"zhiheng/internal/core"
	"zhiheng/internal/goals"
)

const goalToolInstruction = `仅当用户明确使用 /目标 时可建议目标工具。只输出一个 JSON 对象。新建目标使用 {"tool":"setGoal","title":"名称","task":"执行要求","criterion":"验收条件"}。追加条件使用 {"tool":"addAcceptance","criterion":"新的验收条件"}。提出完成申请使用 {"tool":"requestCompletion"}。字段仅单行纯文本，不含员工、目标编号、数据或授权信息。提交后由用户选择目标并确认，未获得确认前不能声称已执行。`

type goalTool struct {
	Tool      string `json:"tool"`
	Title     string `json:"title,omitempty"`
	Task      string `json:"task,omitempty"`
	Criterion string `json:"criterion,omitempty"`
}

func goalCommand(d AgentRun, u core.Actor) bool {
	return d.Kind == "chat" && d.ThreadID != nil && d.BoardID == nil && d.Delegation == "" && d.FlowRunID == nil && d.EmbedID == nil && d.TokenID == nil && strings.HasPrefix(d.Question, "/目标 ") && agentAllowed(u, d.AgentID, "ai:goal:run") && u.Can("ai:goal:view")
}
func parseGoalTool(text string) *goalTool {
	var p goalTool
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	if !goals.ArtifactObject([]byte(text)) || dec.Decode(&p) != nil {
		return nil
	}
	switch p.Tool {
	case "setGoal":
		if !core.Text(p.Title, 64) || !core.Text(p.Task, 900) || !core.Text(p.Criterion, 500) {
			return nil
		}
	case "addAcceptance":
		if p.Title != "" || p.Task != "" || !core.Text(p.Criterion, 500) {
			return nil
		}
	case "requestCompletion":
		if p.Title != "" || p.Task != "" || p.Criterion != "" {
			return nil
		}
	default:
		return nil
	}
	return &p
}
func (p goalTool) summary() string {
	switch p.Tool {
	case "setGoal":
		return fmt.Sprintf("建议创建目标「%s」\n%s\n验收条件 · %s", p.Title, p.Task, p.Criterion)
	case "addAcceptance":
		return "建议追加验收条件 · " + p.Criterion
	default:
		return "申请完成当前目标，请逐项核对产物并确认。"
	}
}
func (a *App) readGoalTool(tx *gorm.DB, u core.Actor, id int64, tool string) (AgentRun, *goalTool, error) {
	var d AgentRun
	if id < 1 {
		return d, nil, core.Bad("无效的提案")
	}
	if err := tx.Where("id=? AND user_id=? AND user_revision=? AND state='succeeded' AND NOT hidden", id, u.ID, u.Revision).First(&d).Error; err != nil {
		return d, nil, err
	}
	var answer aiAnswer
	if !goalCommand(d, u) || json.Unmarshal([]byte(d.Output), &answer) != nil || answer.GoalTool == nil || answer.GoalTool.Tool != tool {
		return d, nil, core.Denied
	}
	if _, _, err := a.authorizeRun(tx, u, d); err != nil {
		return d, nil, err
	}
	return d, answer.GoalTool, nil
}
func (a *App) confirmGoalTool(r *request) (any, error) {
	var p struct {
		RunID int64 `json:"runId"`
	}
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	d, tool, err := a.readGoalTool(r.DB, r.Actor, p.RunID, "setGoal")
	if err != nil {
		return nil, err
	}
	return a.createGoal(r, goalRequest{ParentRunID: &d.ID, Key: fmt.Sprintf("chat-goal-%016d", d.ID), Title: tool.Title, Goal: tool.Task, Criteria: tool.Criterion, Days: 7, Inspect: true, Budget: goalBudget{Turns: 12, Calls: 24}, Checks: []goals.Check{{Kind: "manual"}}, Tasks: []workOrder{{Title: tool.Title, Question: tool.Task, AgentID: d.AgentID, SkillID: d.SkillID}}})
}
func (a *App) linkedProposal(tx *gorm.DB, u core.Actor, b board, cmd int64, name string) (AgentRun, *goalTool, error) {
	d, tool, err := a.readGoalTool(tx, u, cmd, name)
	if err != nil {
		return d, nil, err
	}
	if b.Policy == nil || b.ParentRunID == nil || b.Kind != "goal" || *b.ParentRunID >= cmd || idValue(b.ParentAgentID) != d.AgentID {
		return d, nil, core.Denied
	}
	var parent AgentRun
	if err = tx.Where("id=? AND thread_id=? AND NOT hidden AND user_id=? AND user_revision=?", *b.ParentRunID, *d.ThreadID, u.ID, u.Revision).First(&parent).Error; err != nil {
		return d, nil, err
	}
	t, err := a.getThread(tx, u, *d.ThreadID, true)
	if err != nil || t.State != "open" {
		return d, nil, core.Denied
	}
	if slices.Contains(b.Policy.Commands, cmd) {
		return d, nil, core.Conflict
	}
	return d, tool, nil
}
func (a *App) appendChatCheck(tx *gorm.DB, u core.Actor, b *board, cmd int64) error {
	d, tool, err := a.linkedProposal(tx, u, *b, cmd, "addAcceptance")
	if err != nil {
		return err
	}
	n := len(b.Steps)
	if n == 0 || n >= 48 {
		return core.Conflict
	}
	b.Policy.Checks = append(b.Policy.Checks, goals.Check{Kind: "manual", Revision: 1})
	task := workOrder{AgentID: d.AgentID, SkillID: d.SkillID, Title: fmt.Sprintf("补充验收 %d", n+1), Question: "单独核对以下条件并提交依据，资料不足时请明确说明。" + tool.Criterion, Needs: []int{n}}
	if err = a.addSteps(tx, u, b, []workOrder{task}); err != nil {
		return err
	}
	b.Policy.Commands = append(b.Policy.Commands, cmd)
	b.record(n+1, d.AgentName, "criterion", tool.Criterion)
	return nil
}
