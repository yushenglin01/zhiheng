package planning

import "testing"

func fixture() Snapshot {
	return Snapshot{Mode: "plan", Goal: "核查日报", Options: []Option{
		{Number: 1, Required: true}, {Number: 2, Keywords: []string{"日报"}}, {Number: 3, Fallback: true}, {Number: 4},
	}, Remaining: 3}
}
func TestClosedPlan(t *testing.T) {
	s := fixture()
	e, _ := NewRegistry().Lookup("model")
	for _, v := range []string{`{}`, `{"finish":true}`, `{"steps":[{"option":0}]}`, `{"steps":[{"option":1,"after":[2]}]}`, `{"steps":[{"option":2},{"option":2}]}`, `{"steps":[{"option":3}]}`, `{"steps":[{"option":1,"url":"no"}]}`, `{"steps":[{"option":1}]}{}`, `{"steps":[{"option":1}],"finish":true}`, `{"steps":[{"option":1},{"option":2,"after":[1,1]}]}`} {
		if _, err := e.Propose(s, v); err == nil {
			t.Error(v)
		}
	}
	if _, err := e.Propose(s, `{"steps":[{"option":2},{"option":1,"after":[2]}]}`); err != nil {
		t.Fatal(err)
	}
	s.Remaining = 1
	if _, err := e.Propose(s, `{"steps":[{"option":2}]}`); err == nil {
		t.Fatal("required option starved")
	}
	s.Seen = []Observation{{1, false}}
	if _, err := e.Propose(s, `{"steps":[{"option":1}]}`); err == nil {
		t.Fatal("duplicate")
	}
	if _, err := e.Propose(s, `{"steps":[{"option":3}]}`); err != nil {
		t.Fatal(err)
	}
}
func TestLocalAndSwap(t *testing.T) {
	s := fixture()
	r := NewRegistry()
	l, _ := r.Lookup("local")
	d, err := l.Propose(s, "")
	if err != nil || len(d.Steps) != 2 {
		t.Fatal(d, err)
	}
	s.Mode = "react"
	d, err = l.Propose(s, "")
	if err != nil || len(d.Steps) != 1 || d.Steps[0].Option != 1 {
		t.Fatal(d, err)
	}
	s.Seen = []Observation{{1, false}}
	d, err = l.Propose(s, "")
	if err != nil || d.Steps[0].Option != 3 {
		t.Fatal(d, err)
	}
	s.Seen = append(s.Seen, Observation{3, true})
	s.Remaining = 1
	m, _ := r.Lookup("model")
	if _, err := m.Propose(s, `{"finish":true}`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Propose(s, `{"steps":[{"option":2},{"option":4}]}`); err == nil {
		t.Fatal("react can only emit a single step")
	}
}

func TestDynamicRefinementRejectsUnobservedParameters(t *testing.T) {
	v := Snapshot{Mode: "react", Options: []Option{{Number: 1, Kind: "data", Refine: &Refinement{Rows: []int{3, 1}, Groups: []string{"c3", "day"}}}}, Remaining: 1, Seen: []Observation{{1, true}}}
	m := model{}
	for _, payload := range []string{`{"steps":[{"option":1}]}`, `{"steps":[{"option":1,"drill":{"group":"c1","row":1}}]}`, `{"steps":[{"option":1,"drill":{"group":"c3","row":2}}]}`, `{"steps":[{"option":1,"drill":{"group":"day","row":1,"filterValue":"bad"}}]}`} {
		if _, e := m.Propose(v, payload); e == nil {
			t.Fatal("allowed invalid drill", payload)
		}
	}
	if _, e := m.Propose(v, `{"steps":[{"option":1,"drill":{"group":"day","row":1}}]}`); e != nil {
		t.Fatal(e)
	}
	d, e := (local{}).Propose(v, "")
	if e != nil || len(d.Steps) != 1 || d.Steps[0].Drill.Row != 3 {
		t.Fatal(d, e)
	}
}
