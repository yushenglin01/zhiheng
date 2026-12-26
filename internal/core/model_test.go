package core

import (
	"errors"
	"strings"
	"testing"
)

var columns = []Column{{"c0", "日期", "date"}, {"c1", "部门", "text"}, {"c2", "城市", "text"}, {"c3", "金额", "number"}, {"c4", "订单", "number"}}

func catalog() Spec {
	return Spec{Date: "c0", Dept: "c1", Dimensions: []Dimension{{Key: "c1", Name: "部门", Level: "admin"}, {Key: "c2", Name: "城市", Level: "member"}}, Metrics: []Metric{
		{Key: "sales", Name: "收入", Agg: "sum", Field: "c3", Level: "member"},
		{Key: "avg", Name: "客单", Agg: "ratio", Field: "c3", Denom: "c4", Level: "manager"},
		{Key: "count_all", Name: "记录", Agg: "count", Level: "admin"},
	}}
}
func TestVisibility(t *testing.T) {
	s := catalog()
	if e := s.Validate(columns); e != nil {
		t.Fatal(e)
	}
	for _, v := range []struct {
		role          string
		active        bool
		metrics, dims int
	}{{"admin", true, 3, 2}, {"manager", true, 2, 1}, {"member", true, 1, 1}, {"admin", false, 0, 0}, {"other", true, 0, 0}} {
		a := Actor{Role: v.role, Active: v.active}
		sub := s.For(a)
		if len(sub.Metrics) != v.metrics || len(sub.Dimensions) != v.dims {
			t.Fatalf("wrong scope: %#v", sub)
		}
		if !a.Admin() && (sub.Date != "" || sub.Dept != "" || strings.Contains(JSON(sub), `"field":"c`)) {
			t.Fatal("physical metadata leaked")
		}
		if a.Allows("unknown") {
			t.Fatal("unknown visibility")
		}
	}
	if s.Metrics[0].Field == "" {
		t.Fatal("modified original")
	}
}
func TestValidateSpec(t *testing.T) {
	for k, change := range map[string]func(*Spec){
		"wrong date":      func(s *Spec) { s.Date = "c1" },
		"empty":           func(s *Spec) { s.Metrics = nil },
		"template":        func(s *Spec) { s.Metrics[0].Name = "{{unsafe}}" },
		"identifier":      func(s *Spec) { s.Metrics[0].Key = "a-b" },
		"column":          func(s *Spec) { s.Metrics[0].Key = "c12" },
		"reserved":        func(s *Spec) { s.Metrics[0].Key = "event_time" },
		"duplicate":       func(s *Spec) { s.Metrics[0].Key = "avg" },
		"aggregator":      func(s *Spec) { s.Metrics[0].Agg = "evaluate" },
		"level":           func(s *Spec) { s.Metrics[0].Level = "all" },
		"number":          func(s *Spec) { s.Metrics[0].Field = "c2" },
		"denominator":     func(s *Spec) { s.Metrics[1].Denom = "c3" },
		"unneeded field":  func(s *Spec) { s.Metrics[2].Field = "c4" },
		"dim date":        func(s *Spec) { s.Dimensions[0].Key = "c0" },
		"dup name":        func(s *Spec) { s.Dimensions[0].Name = "客单" },
		"control":         func(s *Spec) { s.Dimensions[0].Name = "部\u0001门" },
		"math with scope": func(s *Spec) { s.Dept = "c3" },
	} {
		t.Run(k, func(t *testing.T) {
			s := catalog()
			change(&s)
			if s.Validate(columns) == nil {
				t.Fatal("unsafe model accepted")
			}
		})
	}
}
func TestCheckQuery(t *testing.T) {
	s := catalog().For(Actor{Role: "member", Active: true})
	p := Plan{Source: 9, From: "2024-01-01", To: "2024-12-31", Metrics: []string{"sales"}, Group: "day"}
	if e := p.Check(s); e != nil {
		t.Fatal(e)
	}
	for _, test := range []struct {
		change func(*Plan)
		code   int
	}{
		{func(p *Plan) { p.Group = "c1" }, 403}, {func(p *Plan) { p.Metrics = []string{"avg"} }, 403},
		{func(p *Plan) { p.FilterBy = "c1"; p.FilterValue = "研发" }, 403},
		{func(p *Plan) { p.FilterBy = "c2" }, 400}, {func(p *Plan) { p.FilterValue = "abc" }, 400},
		{func(p *Plan) { p.From = "2024-02-30" }, 400}, {func(p *Plan) { p.To = "2025-01-01" }, 400},
		{func(p *Plan) { p.Metrics = []string{"sales", "sales"} }, 400}, {func(p *Plan) { p.Source = 0 }, 400},
	} {
		x := p
		test.change(&x)
		if code, _ := Public(x.Check(s)); code != test.code {
			t.Errorf("%#v status=%d", x, code)
		}
	}
}
func TestSafeUserAndErrors(t *testing.T) {
	v := Actor{Login: "name-42", Name: "林", Role: "manager", Dept: "开发", Active: true}
	if !v.Valid() {
		t.Fatal(v)
	}
	v.Dept = "*"
	if v.Valid() {
		t.Fatal("wildcard")
	}
	if status, msg := Public(errors.New("sensitive connection")); status != 500 || strings.Contains(msg, "sensitive") {
		t.Fatal(status, msg)
	}
}
