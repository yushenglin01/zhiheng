package server

import (
	"testing"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
)

func TestBoardInspectionRequiresOneCompleteGrant(t *testing.T) {
	g := core.Grant{Code: "read_1", Scope: "department", Clearance: "member", Codes: []string{"ai:agent:view", "ai:plan:view", "ai:plan:inspect"}}
	u := core.Actor{ID: 4, Dept: "A", Active: true, Role: "member"}
	b := board{OwnerID: 5, Planning: &planConfig{Options: []planBinding{{planChoice: planChoice{Task: workOrder{AgentID: 2}}}}}, Steps: []workStep{{Task: workOrder{AgentID: 1}}}}
	set := func(limits core.Limits, grants ...core.Grant) {
		var e error
		u.Access, e = access.Compile(grants, limits)
		if e != nil {
			t.Fatal(e)
		}
	}
	set(core.Limits{}, g)
	if !canInspectBoard(u, b, "A", "member") || canInspectBoard(u, b, "B", "member") || canInspectBoard(u, b, "A", "admin") {
		t.Fatal("department or role boundary")
	}
	set(core.Limits{Agents: []int64{1}}, g)
	if canInspectBoard(u, b, "A", "member") {
		t.Fatal("subject restriction lost")
	}
	g.Agents = []int64{1}
	g2 := g
	g2.Code = "read_2"
	g2.Agents = []int64{2}
	set(core.Limits{}, g, g2)
	if canInspectBoard(u, b, "A", "member") {
		t.Fatal("must not compose independent grants")
	}
}
func TestGoalToolsClosedSchema(t *testing.T) {
	for _, bad := range []string{
		`{"tool":"setGoal","title":"工作","task":"复盘"}`,
		`{"tool":"requestCompletion","agent":5}`,
		`{"tool":"addAcceptance","criterion":""}`,
		`{"tool":"requestCompletion","tool":"requestCompletion"}`,
		`{"tool":"requestCompletion"}{}`,
	} {
		if parseGoalTool(bad) != nil {
			t.Fatal(bad)
		}
	}
	for _, ok := range []string{`{"tool":"setGoal","title":"工作","task":"复盘","criterion":"范围"}`, `{"tool":"requestCompletion"}`, `{"tool":"addAcceptance","criterion":"日期"}`} {
		if v := parseGoalTool(ok); v == nil || v.summary() == "" {
			t.Fatal(ok)
		}
	}
}
