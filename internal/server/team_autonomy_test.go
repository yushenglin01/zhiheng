package server

import (
	"encoding/json"
	"slices"
	"testing"

	"zhiheng/internal/access"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func testCrew() *crewPolicy {
	return &crewPolicy{ModelID: 2, Skills: []crewSkill{{SkillID: 3, Kind: "chat"}, {SkillID: 9, Kind: "sandbox"}}, Staff: []crewMember{
		{teamMember{1, 3, "总负责", "主管", "chat"}, "chat"},
		{teamMember{2, 3, "复核稿件", "复核", "chat"}, "chat"},
		{teamMember{3, 9, "计算", "计算员", "tool"}, "sandbox"},
		{teamMember{4, 3, "分析", "分析员", "chat"}, "chat"},
	}}
}

func TestCrewStrictDecisions(t *testing.T) {
	for _, raw := range []string{
		`{"finish":true,"Finish":false}`, `{"finish":true,"actor":"admin"}`, `{"finish":true} trailing`,
		`{"tasks":[{"member":2,"arguments":{"code":"a","code":"b"}}]}`,
		`{"tasks":[{"agentId":44,"member":1}]}`, `{"tasks":[{"member":1,"requiresReview":false}]}`,
		`{"tasks":null}`, `{"tasks":[{"title":"\u0000"}]}`, `["finish"]`, `{}{}`,
	} {
		if crewJSON(raw, new(crewDecision)) {
			t.Fatal("accepted ambiguous or unauthorized decision", raw)
		}
	}
	c := testCrew()
	for _, raw := range []string{
		`{"finish":true}`, `{"tasks":[{"member":0,"title":"禁止","question":"派给主管"}]}`,
		`{"tasks":[{"member":3,"title":"无效","question":"越界成员"}]}`,
		`{"tasks":[{"member":2,"title":"违规","question":"注入","arguments":{"code":"x"}}]}`,
		`{"tasks":[{"member":1,"title":"违规","question":"空参数"}]}`,
		`{"finish":true,"tasks":[{"member":2,"title":"冲突","question":"两种指令"}]}`,
	} {
		var d crewDecision
		if !crewJSON(raw, &d) {
			t.Fatal("fixture", raw)
		}
		if _, err := d.orders(c, nil, crewMaxActions); err == nil {
			t.Errorf("invalid assignment %s", raw)
		}
	}
	var d crewDecision
	if !crewJSON(`{"tasks":[{"member":1,"question":"复算通过率","title":"复算","arguments":{"language":"python","code":"print(2+2)"}},{"member":2,"question":"整理结论","title":"成稿"}]}`, &d) {
		t.Fatal("valid proposal rejected")
	}
	if _, e := d.orders(c, []int{2}, 1); e == nil {
		t.Fatal("over budget")
	}
	tasks, e := d.orders(c, []int{2}, 3)
	if e != nil || len(tasks) != 2 || tasks[0].Consult || !tasks[1].Consult || tasks[1].AgentID != 4 || !slices.Equal(tasks[1].Needs, []int{2}) {
		t.Fatal(tasks, e)
	}
	svc := config.Extension{Protocol: "sandbox"}
	if svc.ValidateAction(tasks[0].Arguments) != nil {
		t.Fatal("missing valid arguments")
	}
	if !duplicateCrewTask([]workStep{{PlanRole: "action", Task: tasks[0]}}, tasks[0]) {
		t.Fatal("resubmitted tool")
	}
	tasks[0].Arguments["actor"] = "override"
	if svc.ValidateAction(tasks[0].Arguments) == nil {
		t.Fatal("identity override")
	}
}

func TestCrewStaffGrantAndVersion(t *testing.T) {
	u := core.Actor{Active: true, Role: "admin"}
	u.Access, _ = access.Compile([]core.Grant{access.Builtin("admin")}, core.Limits{})
	c := testCrew()
	if !c.allowed(u) {
		t.Fatal("eligible owner")
	}
	u.Access.Limits.Agents = []int64{1, 2, 3, 4}
	if c.allowed(u) {
		t.Fatal("employee limits bypassed")
	}
	job := crewJob{Name: "记录员", Duty: "记录", Ability: "chat"}
	if !(recruitment{"统计组", []crewJob{job}}).valid(c) {
		t.Fatal("valid role")
	}
	for _, invalid := range []crewJob{job, {"协作主管", "编辑", "chat"}, {"测试岗位", "查询", "web_search"}, {"含链接/", "整理", "chat"}, {"有效", "换\n行", "chat"}} {
		if (recruitment{"统计组", []crewJob{job, invalid}}).valid(c) {
			t.Fatal(invalid)
		}
	}
	cfg := workerConfig{Services: []modelTarget{{Alias: "test"}}, Agent: assistant{Definition: Definition{ID: 4, Revision: 1}}, Skill: skill{Definition: Definition{ID: 3, Revision: 1}}}
	c.Skills[0].Stamp = crewStamp(cfg)
	if !c.matches(cfg) {
		t.Fatal("unmodified binding denied")
	}
	cfg.Agent.Revision++
	if c.matches(cfg) {
		t.Fatal("accepted changed employee")
	}
	cfg.Agent.Revision--
	cfg.Model.Revision++
	if c.matches(cfg) {
		t.Fatal("accepted changed model")
	}
}

func TestCrewCheckpoints(t *testing.T) {
	var steps []workStep
	for _, role := range []string{"staff", "dispatch", "action", "draft", "review", "dispatch", "action", "draft", "review", "dispatch", "action", "action", "action", "action"} {
		steps = append(steps, workStep{State: "accepted", PlanRole: role})
	}
	steps = append(steps, workStep{PlanRole: "action", State: "blocked"})
	refs, remaining := crewRefs(steps)
	if !slices.Equal(refs, []int{3, 7, 8, 9, 11, 12, 13, 14}) || remaining != 0 {
		t.Fatal(refs, remaining)
	}
	p := planConfig{Crew: testCrew(), Runtime: "crew", Phase: "review", Round: 2}
	var got planConfig
	if json.Unmarshal([]byte(core.JSON(p)), &got) != nil || got.Crew.Staff[2].AgentID != 3 || got.Crew.Staff[2].Ability != "sandbox" {
		t.Fatal("lost checkpoint")
	}
	if reviewText(`{"feedback":"没给结论"}`) != "复核格式无效，未采纳" || reviewText(`{"pass":false,"feedback":"补查编号"}`) != "退回修订 · 补查编号" {
		t.Fatal("review lost")
	}
}
