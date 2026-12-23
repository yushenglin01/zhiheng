package server

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

// The caller cannot name a draft. Only the immutable, reviewed result can be
// exported. The report never contains internal prompts, tool code or arguments.
func (a *App) crewDelivery(r *request) (board, string, error) {
	var b board
	if e := ownBoards(r.DB, r.Actor, "team").First(&b, r.ID()).Error; e != nil {
		return b, "", e
	}
	if !b.allows(r.Actor) || b.State != "completed" || b.Planning == nil || b.Planning.Crew == nil || b.Planning.Phase != "finished" {
		return b, "", core.Denied
	}
	c := b.Planning.Crew
	n := c.Delivery
	if n < 1 || n >= len(b.Steps) || b.Steps[n-1].PlanRole != "draft" || b.Steps[n-1].Task.AgentID != c.Staff[0].AgentID {
		return b, "", core.Conflict
	}
	var result string
	for i, step := range b.Steps {
		if step.PlanRole == "" {
			continue // unrelated manual follow-ups
		}
		d, ans, err := a.boardAnswer(r.Ctx(), r.DB, r.Actor, b.ID, step.JobID)
		if err != nil {
			return b, "", err
		}
		if step.State != "accepted" || d.Delegation != b.code() || d.AgentID != step.Task.AgentID || d.PlanRole != step.PlanRole {
			return b, "", core.Denied
		}
		user, err := delegatedIdentity(r.Actor, d.AgentID, b.code())
		if err != nil {
			return b, "", err
		}
		who, err := agentIdentity(user, d.AgentID, d.Kind)
		if err != nil {
			return b, "", err
		}
		if _, err := authorizedExport(r.DB, who, d, ans, "ai:agent:export"); err != nil {
			return b, "", err
		}
		if i+1 == n {
			result = ans.Text
		}
		if i+1 > n && step.PlanRole == "review" && d.AgentID == c.Staff[1].AgentID && slices.Contains(step.Task.Needs, n) {
			var v crewReview
			if result != "" && crewJSON(ans.Text, &v) && v.Pass != nil && *v.Pass && core.Text(v.Feedback, 240) {
				return b, result, store.Fresh(r.DB, r.Actor)
			}
		}
	}
	return b, "", core.Conflict
}

func (a *App) exportCrewDelivery(r *request) (any, error) {
	format := r.Query("format")
	mime := map[string]string{"pdf": "application/pdf", "docx": office.WordType, "pptx": office.PowerPointType, "md": "text/markdown; charset=utf-8"}[format]
	if mime == "" {
		return nil, core.Bad("请选择 Markdown、Word、PowerPoint 或 PDF")
	}
	if r.Token != nil || !r.Actor.Can("ai:agent:export") || !a.limiter.Take("answer-export:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Denied
	}
	b, text, e := a.crewDelivery(r)
	if e != nil {
		return nil, e
	}
	data := []byte(text + "\n")
	if format != "md" {
		report := office.BriefReport(strings.Split(b.Title, " · ")[0], fmt.Sprintf("自主协作任务 #%d　·　第 %d 版　·　独立复核通过", b.ID, b.Planning.Crew.Revisions+1), text)
		data, e = report.Build(format)
		if e != nil {
			return nil, e
		}
	}
	fresh, check, e := a.crewDelivery(r)
	if e != nil {
		return nil, e
	}
	if fresh.Revision != b.Revision || text != check {
		return nil, core.Conflict
	}
	if e := r.Audit(r.DB, "ai.team.export", fmt.Sprintf("#%d · %s · %d", b.ID, format, b.Planning.Crew.Delivery)); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", fmt.Sprintf("attachment; filename=zhiheng-team-%d.%s", b.ID, format))
	r.Header("Cache-Control", "no-store")
	r.Data(200, mime, data)
	return nil, nil
}
