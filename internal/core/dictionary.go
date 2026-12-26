package core

import (
	"slices"
	"strings"
)

// Multiple measures may deliberately share a business term. The planner must
// ask for a choice instead of giving precedence to the first entry.
func Aliases(value string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool {
		return strings.ContainsRune(",，、;；", r)
	}) {
		if term := strings.TrimSpace(part); term != "" {
			out = append(out, term)
		}
	}
	return out
}

func validAliases(s string) bool {
	if s == "" {
		return true
	}
	terms := Aliases(s)
	if !Text(s, 240) || len(terms) < 1 || len(terms) > 8 {
		return false
	}
	for _, term := range terms {
		if !label(term) || strings.ContainsAny(term, "＝=<>") {
			return false
		}
	}
	return true
}

func (s Spec) validateDictionary(fields map[string]string) error {
	if b := s.Business; b != nil {
		for _, text := range []string{b.Topic, b.Grain, b.Calendar} {
			if text != "" && !Text(text, 200) {
				return Bad("业务描述、数据粒度和时间口径分别限 200 字单行文字")
			}
		}
		if len(b.UniqueBy) > 12 {
			return Bad("唯一性检查最多选择 12 列")
		}
		for i, k := range b.UniqueBy {
			if fields[k] == "" || slices.Contains(b.UniqueBy[:i], k) {
				return Bad("唯一性检查列无效或重复")
			}
		}
	}
	for _, d := range s.Dimensions {
		if !validAliases(d.Aliases) {
			return Bad("请检查维度别名，每项至多 8 个，每个至多 40 字")
		}
	}
	for _, m := range s.Metrics {
		if !validAliases(m.Aliases) {
			return Bad("请检查指标别名，每项至多 8 个，每个至多 40 字")
		}
		if m.Divisor != 0 && m.Divisor != 1 && (!slices.Contains([]int{10, 100, 1000, 10000, 1000000}, m.Divisor) || m.Agg == "count" || m.Agg == "distinct" || m.Agg == "ratio") {
			return Bad("请检查指标的单位换算，计数和比率不支持缩放")
		}
		if m.WhereField != "" {
			if fields[m.WhereField] == "" || m.WhereField == s.Dept || m.WhereField == s.Owner || !Text(m.WhereValue, 120) {
				return Bad("指标条件只能选择有效业务列和单个非空等值")
			}
		} else if m.WhereValue != "" {
			return Bad("请选择指标条件字段")
		}
	}
	return nil
}

func (m Metric) SameFormula(n Metric) bool {
	return m.Field == n.Field && m.Agg == n.Agg && m.Denom == n.Denom && m.Unit == n.Unit &&
		max(m.Divisor, 1) == max(n.Divisor, 1) && m.WhereField == n.WhereField && m.WhereValue == n.WhereValue
}
