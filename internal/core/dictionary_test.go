package core

import (
	"strings"
	"testing"
)

func TestBusinessDictionaryVisibilityAndValidation(t *testing.T) {
	initial := func() Spec {
		s := catalog()
		s.Business = &Business{Topic: "采购成本内部说明", Grain: "每行一个订单", Calendar: "按付款日", UniqueBy: []string{"c0", "c2"}}
		s.Metrics[0].Aliases = "回款,流水，收入额"
		s.Metrics[0].Divisor = 100
		s.Metrics[0].WhereField = "c2"
		s.Metrics[0].WhereValue = "内部样本"
		s.Metrics[1].Aliases = "敏感毛利别名"
		s.Dimensions[1].Aliases = "地区、区域;大区；销售区"
		return s
	}
	s := initial()
	if e := s.Validate(columns); e != nil {
		t.Fatal(e)
	}
	u := Actor{Active: true, Role: "member", Access: &Authorization{Check: func(string) bool { return true }, Grants: []Grant{{Codes: []string{"bi:query:execute"}, Clearance: "member", Scope: "all"}}}}
	for _, view := range []Spec{s.For(u), s.Catalog(u, 1)} {
		raw := JSON(view)
		if len(view.Metrics) != 1 || !strings.Contains(raw, "流水") || len(Aliases(view.Dimensions[0].Aliases)) != 4 {
			t.Fatalf("dictionary lost %s", raw)
		}
		for _, deny := range []string{"采购成本", "内部样本", "敏感毛利别名", "whereField", "uniqueBy"} {
			if strings.Contains(raw, deny) {
				t.Fatalf("hidden detail %s", deny)
			}
		}
	}
	for name, mutate := range map[string]func(*Spec){
		"condition on department": func(s *Spec) { s.Metrics[0].WhereField = s.Dept },
		"condition on owner":      func(s *Spec) { s.Owner = "c2" },
		"unknown condition":       func(s *Spec) { s.Metrics[0].WhereField = "c55" },
		"condition value only":    func(s *Spec) { s.Metrics[0].WhereField = "" },
		"missing value":           func(s *Spec) { s.Metrics[0].WhereValue = "" },
		"aliases as filter":       func(s *Spec) { s.Metrics[0].Aliases = "收入=全部" },
		"too many aliases":        func(s *Spec) { s.Dimensions[1].Aliases = strings.Repeat("城市,", 9) },
		"description line break":  func(s *Spec) { s.Business.Topic = "a\nb" },
		"unknown unique key":      func(s *Spec) { s.Business.UniqueBy = []string{"c11"} },
		"duplicate unique key":    func(s *Spec) { s.Business.UniqueBy = []string{"c0", "c0"} },
		"scale formula":           func(s *Spec) { s.Metrics[0].Divisor = 99 },
		"ratio scale":             func(s *Spec) { s.Metrics[1].Divisor = 100 },
		"count scale":             func(s *Spec) { s.Metrics[2].Divisor = 10 },
	} {
		t.Run(name, func(t *testing.T) {
			v := initial()
			mutate(&v)
			if v.Validate(columns) == nil {
				t.Fatal("invalid definition allowed")
			}
		})
	}
	m := s.Metrics[0]
	n := m
	n.Aliases = "另一个名字"
	if !m.SameFormula(n) {
		t.Fatal("alias change shouldn't change computation")
	}
	n.WhereValue = "其他"
	if m.SameFormula(n) {
		t.Fatal("different condition allowed")
	}
	n = m
	n.Divisor = 1000
	if m.SameFormula(n) {
		t.Fatal("different scales compared equal")
	}
}
