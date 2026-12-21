package server

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/rules"
)

func triggerStamp(d AgentRun) string {
	d.ExecutionInput = ""
	return tokenHash(core.JSON([]any{flowStamp(d), d.ToolRevision, d.ToolName}))
}
func (a *App) eventEmployee(tx *gorm.DB, u core.Actor, s triggerSpec, event rules.Event) (AgentRun, error) {
	var d AgentRun
	user, e := delegatedIdentity(u, s.TargetID, "ai:trigger:run")
	if e != nil {
		return d, e
	}
	text, e := event.Expand(s.Question)
	if e != nil {
		return d, e
	}
	if e = a.prepareRun(tx, user, s.TargetID, "", runInput{SkillID: s.SkillID, Question: text, SourceID: s.SourceID}, &d); e != nil {
		return d, e
	}
	d.Delegation = "ai:trigger:run"
	if d.Kind == "tool" {
		return d, core.Bad("触发器不直接派发工具，请在协作团队逐次审批")
	}
	return d, nil
}
func eventFlow(tx *gorm.DB, u core.Actor, t autoTrigger) (flow, error) {
	var f flow
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=? AND enabled", u.ID).First(&f, t.Spec.TargetID).Error; e != nil {
		return f, e
	}
	if f.Version != t.Spec.Version {
		return f, core.Conflict
	}
	v, e := published(tx, f.ID, f.Version)
	if e != nil {
		return f, e
	}
	action := "hook"
	if t.Pattern == "cron" {
		action = "schedule"
	}
	if v.UserRevision != u.Revision || flowActions(u, v.Spec, action) != nil || flowActions(u, v.Spec, "run") != nil {
		return f, core.Denied
	}
	for k, q := range t.Spec.Inputs {
		found := false
		for _, p := range v.Spec.Inputs {
			found = found || p.Key == k
		}
		if !found || !core.Text(q, 400) {
			return f, core.Bad("请使用已发布的工作流参数")
		}
		if strings.Contains(q, "{{") && len(v.Spec.Recipients) > 0 {
			return f, core.Bad("投递流程不接收外部动态内容")
		}
	}
	return f, nil
}
func (a *App) checkTrigger(tx *gorm.DB, u core.Actor, t *autoTrigger) error {
	s := t.Spec
	if s.TargetID <= 0 || s.SourceID != nil && *s.SourceID <= 0 || s.Target != "agent" && (s.SkillID != 0 || s.SourceID != nil || s.Question != "") || s.Target != "flow" && (s.Version != 0 || len(s.Inputs) > 0) {
		return core.Bad("触发目标参数无效")
	}
	if t.Pattern == "agent_lifecycle" && (!u.Can("ai:agent:view") || s.Filter.RefID > 0 && !agentAllowed(u, s.Filter.RefID, "ai:agent:view")) {
		return core.Denied
	}
	if t.Pattern == "workflow_completion" {
		if !u.Can("ai:flow:view") {
			return core.Denied
		}
		if s.Filter.RefID > 0 {
			var src flow
			if e := tx.Where("owner_id=?", u.ID).First(&src, s.Filter.RefID).Error; e != nil {
				return e
			}
		}
	}
	if t.Pattern == "cron" && t.Enabled {
		next, e := s.Filter.Next(time.Now())
		if e != nil {
			return e
		}
		t.NextAt = &next
	}
	sample := rules.Event{Message: rules.Message{Topic: t.Pattern, Content: "样例", Channel: "intranet", Sender: "sender", EventID: "test"}, Phase: "enabled", RefID: 1}
	switch s.Target {
	case "agent":
		if !core.Text(s.Question, 480) || s.SkillID < 1 {
			return core.Bad("请填写 480 字以内的任务模板和员工技能")
		}
		d, e := a.eventEmployee(tx, u, s, sample)
		if e != nil {
			return e
		}
		t.Stamp = triggerStamp(d)
	case "pipeline":
		if t.Pattern != "cron" || !u.Can(labPermission) {
			return core.Denied
		}
		var b wikiBook
		if e := tx.Where("owner_id=?", u.ID).First(&b, s.TargetID).Error; e != nil {
			return e
		}
		if e := requireFeature(tx, wikiJobs, u.ID, b.ID); e != nil {
			return e
		}
		if _, e := b.labAccess(tx, u, false); e != nil {
			return e
		}
		p, e := b.labSettings(tx)
		if e != nil {
			return e
		}
		if p.Revision == 0 || p.OwnerRevision != u.Revision {
			return core.Bad("请先在知识加工中保存当前配置")
		}
		t.Stamp = tokenHash(core.JSON([]any{b.sourceSet(), p.Revision, p.Stamp}))
	case "wiki":
		if !u.Can("ai:library:curate") {
			return core.Denied
		}
		var w wikiBook
		if e := tx.Where("owner_id=?", u.ID).First(&w, s.TargetID).Error; e != nil {
			return e
		}
	case "flow":
		if _, e := eventFlow(tx, u, *t); e != nil {
			return e
		}
		for _, q := range s.Inputs {
			if _, e := sample.Expand(q); e != nil {
				return e
			}
		}
	default:
		return core.Bad("请选择员工、工作流或专题")
	}
	return nil
}
func (a *App) dispatchEvent(tx *gorm.DB, u core.Actor, t autoTrigger, x eventReceipt, rid string) (int64, error) {
	s := t.Spec
	switch s.Target {
	case "agent":
		d, e := a.eventEmployee(tx, u, s, x.Body)
		if e != nil {
			return 0, e
		}
		if triggerStamp(d) != t.Stamp {
			return 0, core.Conflict
		}
		n, e := lockQueue(tx, u.ID)
		if e != nil {
			return 0, e
		}
		if n == 0 {
			return 0, core.Fail(429, "队列已满")
		}
		d.RequestID = rid
		d.PublicKey = fmt.Sprintf("event:%d", x.ID)
		if e := tx.Create(&d).Error; e != nil {
			return 0, e
		}
		return d.ID, nil
	case "flow":
		f, e := eventFlow(tx, u, t)
		if e != nil {
			return 0, e
		}
		args := map[string]string{}
		for k, v := range s.Inputs {
			if args[k], e = x.Body.Expand(v); e != nil {
				return 0, e
			}
		}
		var b flowRun
		if e = a.submitFlowValues(tx, f, "event", fmt.Sprint(x.ID), rid, &b, args); e != nil {
			return 0, e
		}
		return b.ID, nil
	case "pipeline":
		if t.Pattern != "cron" || !u.Can(labPermission) {
			return 0, core.Denied
		}
		var b wikiBook
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", u.ID).First(&b, s.TargetID).Error; e != nil {
			return 0, e
		}
		if e := b.updateSources(tx, u.WithAction("ai:library:curate"), false); e != nil {
			return 0, e
		}
		if _, e := b.labAccess(tx, u, false); e != nil {
			return 0, e
		}
		p, e := b.labSettings(tx)
		if e != nil {
			return 0, e
		}
		if p.OwnerRevision != u.Revision || t.Stamp != tokenHash(core.JSON([]any{b.sourceSet(), p.Revision, p.Stamp})) {
			return 0, core.Conflict
		}
		var j wikiJob
		if e = j.enqueue(tx, b, u, p, "process", "", "cron", 0); e != nil {
			if code, _ := core.Public(e); code == 409 {
				return 0, core.Fail(429, "已有加工任务")
			}
			return 0, e
		}
		return j.ID, nil
	case "wiki":
		if !u.Can("ai:library:curate") {
			return 0, core.Denied
		}
		var w wikiBook
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", u.ID).First(&w, s.TargetID).Error; e != nil {
			return 0, e
		}
		return w.ID, w.updateSources(tx, u, false)
	}
	return 0, core.Denied
}
