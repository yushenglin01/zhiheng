package server

import (
	"testing"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
)

func TestPlanTeams(t *testing.T) {
	cfg := teamConfig{LeadID: 1, Members: []teamMember{{1, 51, "经营", "数据", "data"}, {2, 52, "文档", "资料", "knowledge"}, {3, 53, "写作", "作家", "chat"}, {4, 54, "工单", "系统", "tool"}}}
	sid := int64(1)
	got, e := decompose(cfg, teamRequest{Goal: "昨天投放消耗；再由@资料 ROI 的定义", SourceID: &sid, Share: true, Rounds: 1})
	if e != nil || len(got) != 3 || got[0].AgentID != 1 || got[1].AgentID != 2 || got[2].AgentID != 3 || len(got[2].Needs) != 2 || !got[2].Consult {
		t.Fatal(got, e)
	}
	for _, bad := range []string{"@未知 任务", "@数据 @资料 任务", "@数据"} {
		if _, e := decompose(cfg, teamRequest{Goal: bad}); e == nil {
			t.Fatal(bad)
		}
	}
	for _, v := range [][]int{{1, 1}, {0}, {3}} {
		if (workOrder{AgentID: 2, SkillID: 2, Title: "核对", Question: "核对", Needs: v}).valid(2) == nil {
			t.Error(v)
		}
	}
}
func TestTeamRoleIntersection(t *testing.T) {
	a := core.Grant{Code: "team", Clearance: "member", Scope: "department", Codes: []string{"ai:agent:view", "ai:agent:run", "ai:team:view", "ai:team:run"}}
	b := core.Grant{Code: "data", Clearance: "member", Scope: "all", Codes: []string{"ai:agent:view", "ai:agent:run", "bi:query:execute", "bi:ask:execute"}}
	u := core.Actor{Role: "member", Active: true}
	var e error
	u.Access, e = access.Compile([]core.Grant{a, b}, core.Limits{})
	if e != nil {
		t.Fatal(e)
	}
	w, e := delegatedIdentity(u, 3, "ai:team:run")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = agentIdentity(w, 3, "data"); e == nil {
		t.Error("combined independent roles")
	}
	u.Access.Limits.Agents = []int64{5}
	if _, e = delegatedIdentity(u, 3, "ai:team:run"); e == nil {
		t.Fatal("ignored per-user employee restriction")
	}
}
