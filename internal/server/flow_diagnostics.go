package server

import (
	"fmt"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/workflow"
)

func (a *App) inspectFlow(r *request) (any, error) {
	var in struct {
		Source string `json:"source"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if !a.limiter.Take("flow-inspect:"+r.Actor.Login, 60, time.Minute) {
		return nil, core.Fail(429, "请稍后重试")
	}
	spec, issues := workflow.Inspect(in.Source)
	if len(issues) == 0 {
		for i, n := range spec.Nodes {
			if n.Kind != "agent" {
				continue
			}
			k := fmt.Sprintf("$.nodes[%d]", i)
			u, e := flowIdentity(r.Actor, n.AgentID, false)
			if e != nil {
				issues = append(issues, workflow.Diagnostic{Path: k + ".agentId", Message: "没有权限以此员工运行工作流"})
				continue
			}
			c, _, e := a.resolveEmployee(r.DB, u, n.AgentID, n.SkillID)
			if e != nil || c.Agent.RequiresReview || c.Skill.Kind == "tool" {
				issues = append(issues, workflow.Diagnostic{Path: k + ".skillId", Message: "员工与技能不可用，或该任务需要单独审批"})
				continue
			}
			if c.Skill.Kind == "data" && n.SourceID == nil {
				issues = append(issues, workflow.Diagnostic{Path: k + ".sourceId", Message: "问数任务须指定数据源"})
			}
		}
	}
	if len(issues) == 0 {
		p, e := a.checkFlow(r.DB, r.Actor, spec, "edit")
		if e == nil {
			return obj{"valid": true, "issues": issues, "nodes": len(p.Spec.Nodes), "spec": spec}, nil
		}
		code, msg := core.Public(e)
		if code >= 500 {
			return nil, e
		}
		issues = append(issues, workflow.Diagnostic{Path: "$", Message: msg})
	}
	return obj{"valid": false, "issues": issues}, nil
}
