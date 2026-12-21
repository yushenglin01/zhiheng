package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/goals"
)

func (b *board) beginGoalAttempt(tx *gorm.DB, i int, d AgentRun) error {
	if b.Policy == nil {
		return nil
	}
	g := b.Policy
	g.Used++
	if v := b.supplied(i + 1); v != nil && v.ConsumedBy == 0 {
		v.ConsumedBy = d.ID
	}
	check := g.Checks[i]
	return tx.Create(&goalAttempt{BoardID: b.ID, RunID: d.ID, Step: i + 1, Generation: len(b.Steps[i].Past) + 1, CheckRevision: check.Revision, Slot: check.Slot, State: "assigned"}).Error
}
func goalJSON(kind string, ans aiAnswer) []byte {
	switch kind {
	case "data":
		if ans.Result != nil {
			return []byte(core.JSON(ans.Result.Total))
		}
	case "knowledge":
		if ans.Evidence != nil {
			return []byte(core.JSON(ans.Evidence))
		}
	case "tool":
		if len(ans.Structured) > 0 {
			return ans.Structured
		}
	}
	return []byte(strings.TrimSpace(ans.Text))
}
func evidenceFor(d AgentRun, c goals.Check) (bool, string, string) {
	var ans aiAnswer
	if json.Unmarshal([]byte(d.Output), &ans) != nil {
		return false, "结果无法解析", ""
	}
	text := strings.TrimSpace(ans.Text)
	raw := goalJSON(d.Kind, ans)
	switch d.Kind {
	case "data":
		if ans.Result == nil || len(ans.Result.Total) == 0 {
			return false, "没有有效的汇总结果", ""
		}

	case "knowledge":
		if ans.Evidence == nil || len(ans.Evidence.Items) == 0 {
			return false, "没有检索到有效的来源", ""
		}
		for _, x := range ans.Evidence.Items {
			text += "\n" + x.Title + " " + x.Content
		}

	case "tool":

	case "chat":
	default:
		return false, "未知产物", ""
	}
	valid, detail := c.Assess(text, raw)
	return valid, detail, tokenHash(string(raw))
}
func (b *board) evaluateGoal(tx *gorm.DB, i int, j AgentRun) error {
	g := b.Policy
	check := g.Checks[i]
	s := &b.Steps[i]
	var row goalAttempt
	if e := tx.Where("run_id=? AND board_id=? AND step=? AND check_revision=?", j.ID, b.ID, i+1, check.Revision).First(&row).Error; e != nil {
		return e
	}
	now := time.Now()
	state := "blocked"
	detail := s.Issue
	if j.State == "succeeded" {
		var d AgentRun
		if e := tx.Select("kind,output").First(&d, j.ID).Error; e != nil {
			return e
		}
		ok, msg, h := evidenceFor(d, check)
		detail = msg
		row.Digest = h
		if check.Slot != "" {
			var ans aiAnswer
			if json.Unmarshal([]byte(d.Output), &ans) == nil {
				raw := goalJSON(d.Kind, ans)
				if goals.ArtifactObject(raw) {
					art, err := b.publishVersion(tx, i+1, j.ID, check.Slot, "employee", string(raw))
					if err != nil {
						return err
					}
					row.ArtifactID = &art.ID
				} else if ok {
					ok = false
					detail = "托管产物须为不超过 32,000 字节的 JSON 对象"
				}
			}
		}
		if ok {
			state = "accepted"
			if b.Inspect || check.Kind == "manual" {
				state = "inspect"
			}
			signal := "plain"
			if len(s.Past) > 0 {
				signal = "revised"
			} else if check.Kind == "json" {
				signal = "shape"
			}
			decision, err := decide(tx, "goal", state, signal)
			if err != nil {
				return err
			}
			if state != decision {
				detail += "，策略要求人工验收"
				state = decision
			}
		} else if d.Kind == "chat" && g.Budget.Repairs > len(s.Past) && h != "" {
			// Only ask for a revision after a definitive response. Never retry
			// an ambiguous result, a tool call or a repeated unchanged artifact.
			var repeated int64
			if e := tx.Model(&goalAttempt{}).Where("board_id=? AND step=? AND digest=?", b.ID, i+1, h).Count(&repeated).Error; e != nil {
				return e
			}
			if repeated == 0 {
				s.Past = append(s.Past, j.ID)
				s.JobID = 0
				s.Feedback = msg
				s.Stamp = ""
				state = "waiting"
				detail += "，将按要求修订"
			} else {
				detail += "，连续产物未变化，已停止重试"
			}
		}
	}
	s.State = state
	s.Issue = ""
	if state == "blocked" {
		s.Issue = detail
	}
	row.State = state
	row.Detail = detail
	row.EndedAt = &now
	if state == "waiting" {
		row.State = "revision"
	}
	if e := tx.Save(&row).Error; e != nil {
		return e
	}
	b.record(i+1, s.Agent, row.State, detail)
	if g.Budget.Cooldown > 0 {
		until := now.Add(time.Duration(g.Budget.Cooldown) * time.Second)
		g.After = &until
	}
	calls, e := goalCalls(tx, b.ID)
	if e != nil {
		return e
	}
	g.ModelCalls = calls
	return nil
}
func (b *board) goalBudgetStop(s *workStep) bool {
	if b.Policy == nil {
		return false
	}
	g := b.Policy
	if g.Budget.Turns > 0 && g.Used >= g.Budget.Turns {
		b.Issue = "已达到任务轮次预算，调整后继续"
	} else if s.Kind == "chat" && g.Budget.Calls > 0 && g.ModelCalls >= g.Budget.Calls {
		b.Issue = "已达到模型调用预算，调整后继续"
	} else {
		return false
	}
	b.State = "paused"
	b.record(0, "系统", "paused", b.Issue)
	return true
}
func (b *board) goalConsent(tx *gorm.DB, step int, s *workStep, accept bool) error {
	if b.Policy == nil || s.State != "inspect" {
		return nil
	}
	state := "returned"
	if accept {
		state = "accepted"
	}
	res := tx.Model(&goalAttempt{}).Where("board_id=? AND step=? AND run_id=? AND check_revision=? AND state='inspect' AND digest<>''", b.ID, step, s.JobID, b.Policy.Checks[step-1].Revision).Updates(obj{"state": state, "detail": map[bool]string{true: "发起人确认验收", false: "发起人要求修订"}[accept]})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return core.Conflict
	}
	return nil
}
func (b *board) verifyChecklist(tx *gorm.DB) error {
	if b.Policy == nil {
		return nil
	}
	var n int64
	if e := tx.Model(&goalAttempt{}).Where("board_id=? AND state='accepted' AND digest<>''", b.ID).Count(&n).Error; e != nil {
		return e
	}
	if int(n) != len(b.Steps) {
		return fmt.Errorf("unexpected acceptance count for goal %d", b.ID)
	}
	return nil
}
