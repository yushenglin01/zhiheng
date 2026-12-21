package workflow

import (
	"testing"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func example() Spec {
	source := int64(1)
	return Spec{Name: "经营周报", Recipients: []int64{2}, Nodes: []Node{
		{Key: "join", Name: "汇总", Kind: "merge", Needs: []string{"spend", "roi"}},
		{Key: "spend", Name: "取数", Kind: "agent", Question: "昨天投放消耗", SourceID: &source, AgentID: 1, SkillID: 1},
		{Key: "roi", Name: "口径", Kind: "agent", Question: "投放 ROI", AgentID: 2, SkillID: 2},
		{Key: "review", Name: "复核", Kind: "approval", Needs: []string{"join"}},
		{Key: "send", Name: "分发", Kind: "delivery", Needs: []string{"review"}},
	}}
}
func TestGraph(t *testing.T) {
	if e := example().Validate(); e != nil {
		t.Fatal(e)
	}
	for i, change := range []func(*Spec){
		func(s *Spec) { s.Nodes[1].Needs = []string{"join"} },
		func(s *Spec) { s.Nodes[0].Needs = []string{"spend", "spend"} },
		func(s *Spec) { s.Nodes[2].Key = "spend" },
		func(s *Spec) { s.Nodes[2].Needs = []string{"missing"} },
		func(s *Spec) { s.Nodes[4].Needs = []string{"join"} },
		func(s *Spec) { s.Nodes[1].Follow = true },
		func(s *Spec) { s.Nodes[0].Question = "extra" },
		func(s *Spec) { s.Recipients = nil },
		func(s *Spec) { s.Recipients = []int64{2, 2} },
		func(s *Spec) { s.Nodes[2].Kind = "command" },
		func(s *Spec) { s.Nodes[0].Branch = "no" },
		func(s *Spec) { s.Nodes[0].Needs = []string{"spend"} },
	} {
		s := example()
		change(&s)
		if s.Validate() == nil {
			t.Errorf("invalid graph accepted %d", i)
		}
	}
}
func TestGateAndJoin(t *testing.T) {
	v := 4.0
	n := Node{Key: "gate", Kind: "gate", Name: "阈值", Metric: "spend", Operator: "gte", Value: &v, Needs: []string{"spend"}}
	if decision, e := n.Decide(core.Row{"spend": 4.0}); decision != "yes" || e != nil {
		t.Fatal(decision, e)
	}
	if _, e := n.Decide(core.Row{"spend": nil}); e == nil {
		t.Fatal("null must not become zero")
	}
	s := example()
	s.Nodes = s.Nodes[:3]
	s.Recipients = nil
	s.Nodes[2].Needs = []string{"gate"}
	s.Nodes[2].Branch = "yes"
	s.Nodes = append(s.Nodes, n)
	if e := s.Validate(); e != nil {
		t.Fatal(e)
	}
	state := map[string]Progress{"spend": {State: "succeeded"}, "gate": {State: "succeeded", Branch: "no"}}
	if r, skip := s.Nodes[2].Ready(state); !r || !skip {
		t.Fatal("false branch executed")
	}
	if r, _ := s.Nodes[0].Ready(state); r {
		t.Fatal("join accepted unsettled branch")
	}
	state["roi"] = Progress{State: "skipped"}
	if r, skip := s.Nodes[0].Ready(state); !r || skip {
		t.Fatal("one active branch should reach join")
	}
}
func TestSchedules(t *testing.T) {
	tm := time.Date(2026, 12, 20, 8, 0, 0, 0, config.Shanghai).UTC()
	if v, e := (*Schedule)(nil).Next(tm); v != nil || e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		s    Schedule
		want string
	}{
		{Schedule{"daily", "08:00", 0}, "2026-12-21 08:00"},
		{Schedule{"daily", "08:01", 0}, "2026-12-20 08:01"},
		{Schedule{"weekly", "08:00", 7}, "2026-12-27 08:00"},
		{Schedule{"weekly", "07:59", 1}, "2026-12-21 07:59"},
	} {
		v, e := test.s.Next(tm)
		if e != nil || v.Format("2006-01-02 15:04") != test.want {
			t.Fatal(test, e, v)
		}
	}
	for _, s := range []Schedule{{"cron", "08:00", 0}, {"daily", "24:00", 0}, {"weekly", "08:00", 0}, {"daily", "1:01", 0}} {
		if _, e := s.Next(tm); e == nil {
			t.Fatal("invalid schedule", s)
		}
	}
}
