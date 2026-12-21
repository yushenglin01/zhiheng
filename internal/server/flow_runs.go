package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
	"zhiheng/internal/workflow"
)

type flowSummary struct {
	flowRun
	Applicant  string `json:"applicant,omitempty"`
	Department string `json:"department,omitempty"`
	CanReview  bool   `json:"canReview"`
}

func (a *App) flowRuns(r *request) (any, error) {
	tab := r.Query("tab")
	review := tab == "review"
	q := r.DB.Model(&flowRun{})
	switch tab {
	case "review":
		if !r.Actor.Can("ai:flow:review") {
			return nil, core.Denied
		}
		candidates := r.DB.Model(&store.User{}).Where("active AND NOT must_change AND id<>?", r.Actor.ID)
		if !r.Actor.Admin() {
			candidates = candidates.Where("dept=? AND role<>'admin'", r.Actor.Dept)
		}
		q = q.Where("state='review' AND origin_id IS NULL AND owner_id IN (?) AND created_at>now()-interval '24 hours'", candidates.Select("id"))
		allowed := filterEmployees(r.DB.Table("ai_runs ar").Select("ar.id"), r.Actor, "ai:flow:review", "ar.agent_id")
		q = q.Where("NOT EXISTS (SELECT 1 FROM ai_runs j WHERE j.flow_run_id=ai_flow_runs.id AND j.id NOT IN (?))", allowed)
	case "inbox":
		if !r.Actor.Can("ai:flow:receive") {
			return nil, core.Denied
		}
		q = q.Where("owner_id=? AND user_revision=? AND state='succeeded' AND origin_id IN (SELECT id FROM ai_flow_runs WHERE state='succeeded')", r.Actor.ID, r.Actor.Revision)
	case "mine", "":
		q = q.Where("owner_id=? AND user_revision=? AND origin_id IS NULL", r.Actor.ID, r.Actor.Revision)
	default:
		return nil, core.Bad("未知的工作流列表")
	}
	var rows []flowRun
	if e := q.Order("id DESC").Limit(100).Find(&rows).Error; e != nil {
		return nil, e
	}
	result := []flowSummary{}
	for _, x := range rows {
		// Gate outcomes can reveal restricted metric values. Only the verified detail endpoint may return them.
		x.Progress = nil
		row := flowSummary{flowRun: x}
		if review {
			c, e := flowContextFor(r.DB, x, true)
			if e != nil {
				if businessFailure(e) {
					continue
				}
				return nil, e
			}
			if !mayReview(r.Actor, c.Owner, c.Version) {
				continue
			}
			row.Applicant = c.Owner.Name
			row.Department = c.Owner.Dept
			row.CanReview = true
		}
		result = append(result, row)
	}
	return result, nil
}

func (a *App) flowDetail(r *request) (any, error) { return a.readFlow(r, "") }

func (a *App) readFlow(r *request, format string) (any, error) {
	var x flowRun
	review := r.Query("review") == "1"
	q := r.DB
	if review {
		if !r.Actor.Can("ai:flow:review") {
			return nil, core.Denied
		}
		q = q.Where("state='review' AND origin_id IS NULL AND created_at>now()-interval '24 hours'")
	} else {
		q = q.Where("owner_id=? AND user_revision=?", r.Actor.ID, r.Actor.Revision)
	}
	if e := q.First(&x, r.ID()).Error; e != nil {
		return nil, e
	}
	if format != "" && x.State != "succeeded" {
		return nil, core.Conflict
	}
	c, e := flowContextFor(r.DB, x, review)
	if e != nil {
		return nil, e
	}
	spec := c.Version.Spec
	if review && !mayReview(r.Actor, c.Owner, c.Version) {
		return nil, core.Denied
	}
	if x.OriginID != nil {
		if x.State != "succeeded" || !r.Actor.Can("ai:flow:receive") {
			return nil, core.Missing
		}
		spec.Recipients = nil
		spec.Schedule = nil
		spec.Note = ""
	}
	jobs, e := flowTasks(r.DB, x)
	if e != nil {
		return nil, e
	}
	if e := a.checkTasks(r.DB, c, jobs); e != nil {
		return nil, e
	}
	output := obj{"inputs": c.Version.parameters, "run": x, "spec": spec, "applicant": c.Owner.Name, "department": c.Owner.Dept, "canReview": review}
	if len(spec.Recipients) > 0 {
		type recipient struct {
			Name string `json:"name"`
			Dept string `json:"department"`
		}
		var names []recipient
		query := r.DB.Table("users").Select("name,dept").Where("id IN ?", spec.Recipients)
		if !r.Actor.Admin() {
			query = query.Where("dept=? AND role<>'admin'", r.Actor.Dept)
		}
		if e := query.Order("id").Find(&names).Error; e != nil {
			return nil, e
		}
		output["recipients"] = names
	}
	if review {
		// Reviewers see the execution instructions and intended recipients only.
		// Branch decisions, data, knowledge hits and model output stay confidential.
		x.Progress = nil
		output["run"] = x
		intent := map[string]obj{}
		for k, d := range jobs {
			intent[k] = obj{"employee": d.AgentName, "skill": d.SkillName, "input": d.ExecutionInput, "sourceId": d.SourceID, "version": d.ReleaseID}
		}
		output["intent"] = intent
		return output, r.Audit(r.DB, "ai.flow.preview", fmt.Sprint(x.ID))
	}
	if x.State == "succeeded" || x.State == "review" {
		results := map[string]obj{}
		answers := map[string]aiAnswer{}
		var sections []office.Section
		for _, n := range spec.Nodes {
			if n.Kind != "agent" || x.Progress[n.Key].State != "succeeded" {
				continue
			}
			d := jobs[n.Key]
			if d.State != "succeeded" {
				return nil, core.Conflict
			}
			_, who, e := a.authorizeRun(r.DB, c.User, d)
			if e != nil {
				return nil, e
			}
			var answer aiAnswer
			if e := json.Unmarshal([]byte(d.Output), &answer); e != nil {
				return nil, e
			}
			if format != "" {
				who, e = exportIdentity(r.DB, who, d, answer)
				if e != nil {
					return nil, e
				}
			}
			if e := a.verifyAnswer(r.Ctx(), r.DB, who, d, answer); e != nil {
				return nil, e
			}
			results[n.Key] = obj{"run": d, "question": d.Question, "answer": answer}
			answers[n.Key] = answer
			if format != "" {
				sections = append(sections, reportSection(n.Name, d, answer))
			}
		}
		env, e := computeFlow(spec, x, c.Version.parameters, jobs)
		if e != nil {
			return nil, e
		}
		generated := map[string]string{}
		for _, n := range spec.Nodes {
			if n.Kind != "compose" && n.Kind != "write_memory" && n.Kind != "merge" {
				continue
			}
			if v, ok := env.Outputs[n.Key]; ok {
				generated[n.Key] = v.Text
				if format != "" && n.Kind == "compose" && v.Text != "" {
					sections = append(sections, office.Section{Title: n.Name, Context: "组合内容", Notes: []string{v.Text}})
				}
			}
		}
		output["generated"] = generated
		if format != "" {
			return a.writeFlowReport(r, x, format, sections, jobs, answers)
		}
		// Revalidate even if a remote citation lookup took several seconds.
		if _, e := flowContextFor(r.DB, x, false); e != nil {
			return nil, e
		}
		if e := a.checkTasks(r.DB, c, jobs); e != nil {
			return nil, e
		}
		if e := r.Audit(r.DB, "ai.flow.read", fmt.Sprint(x.ID)); e != nil {
			return nil, e
		}
		output["results"] = results
		output["summary"] = summarizeFlow(spec, answers)
	}
	return output, nil
}

// Merge only verified results from this subject. Do not forward retrieved
// passages, query rows or other employees' answers to another model.
func summarizeFlow(spec workflow.Spec, answers map[string]aiAnswer) []string {
	lines := []string{}
	for _, n := range spec.Nodes {
		out, ok := answers[n.Key]
		if !ok {
			continue
		}
		text := out.Text
		if out.Evidence != nil && len(out.Evidence.Items) > 0 {
			hit := out.Evidence.Items[0]
			text = hit.Title + " · " + hit.Content
		}
		if len([]rune(text)) > 220 {
			text = string([]rune(text)[:220]) + "…"
		}
		lines = append(lines, n.Name+"　"+strings.TrimSpace(text))
	}
	return lines
}
func (a *App) decideFlow(tx *gorm.DB, r *request, id int64, decision, reason string, stopped *[]int64) error {
	if !slices.Contains([]string{"approve", "reject"}, decision) || !core.Text(reason, 240) {
		return core.Bad("请填写 1 至 240 字的审批意见")
	}
	var x flowRun
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&x, id).Error; e != nil {
		return e
	}
	if x.State != "review" || x.OriginID != nil || time.Since(x.CreatedAt) >= 24*time.Hour {
		return core.Conflict
	}
	c, e := flowContextFor(tx, x, true)
	if e != nil {
		return e
	}
	if !mayReview(r.Actor, c.Owner, c.Version) {
		return core.Denied
	}
	jobs, e := flowTasks(tx, x)
	if e != nil {
		return e
	}
	if e := a.checkTasks(tx, c, jobs); e != nil {
		return e
	}
	now := time.Now()
	x.ReviewBy = &r.Actor.ID
	x.ReviewerRevision = &r.Actor.Revision
	x.ReviewedAt = &now
	x.Reason = reason
	if decision == "reject" {
		if e := endFlow(tx, &x, "rejected", "复核未通过", stopped); e != nil {
			return e
		}
	} else {
		for id, revision := range c.Version.Recipients {
			u, e := flowUser(tx, id, revision)
			if e != nil || !maySendTo(c.Owner, u) {
				return core.Fail(409, "收件人授权已变更，请取消后重新发布")
			}
		}
		x.State = "running"
		x.NextCheck = &now
		if e := tx.Save(&x).Error; e != nil {
			return e
		}
	}
	return r.Audit(tx, "ai.flow."+decision, fmt.Sprint(x.ID))
}
func (a *App) flowReview(r *request) (any, error) {
	var p struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !slices.Contains([]string{"approve", "reject"}, p.Decision) || !core.Text(p.Reason, 240) {
		return nil, core.Bad("请填写 1 至 240 字的审批意见")
	}
	var stopped []int64
	e := r.manage(func(tx *gorm.DB) error {
		return a.decideFlow(tx, r, r.ID(), p.Decision, p.Reason, &stopped)
	})
	if e == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return obj{"ok": true}, e
}
func (a *App) cancelFlow(r *request) (any, error) {
	var stopped []int64
	e := r.manage(func(tx *gorm.DB) error {
		var x flowRun
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=? AND user_revision=? AND origin_id IS NULL", r.Actor.ID, r.Actor.Revision).First(&x, r.ID()).Error; e != nil {
			return e
		}
		if x.NextCheck == nil {
			return core.Conflict
		}
		if e := endFlow(tx, &x, "cancelled", "发起人已取消", &stopped); e != nil {
			return e
		}
		return r.Audit(tx, "ai.flow.cancel", fmt.Sprint(x.ID))
	})
	if e == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return obj{"ok": true}, e
}
