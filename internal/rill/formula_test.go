package rill

import (
	"fmt"
	"strings"
	"testing"
	"zhiheng/internal/core"
)

func TestScaledAndFilteredMeasures(t *testing.T) {
	value := "O'Hara {{demo}} 支付成功"
	m := core.Metric{Key: "revenue", Field: "c3", Denom: "c4", WhereField: "c5", WhereValue: value}
	for _, test := range []struct {
		agg, unit string
		scale     int
		key       string
		n         int
	}{
		{"count", "单", 0, "count(CASE WHEN", 1}, {"distinct", "位", 0, "count(distinct CASE WHEN", 1},
		{"sum", "元", 100, ") / 100", 1}, {"difference", "元", 100, ") - sum(", 2},
		{"ratio", "%", 0, "100.0 * sum(", 2}, {"avg", "", 1000, ") / 1000", 1},
	} {
		m.Agg, m.Unit, m.Divisor = test.agg, test.unit, test.scale
		out := formula(m)
		if strings.Contains(out, value) || !strings.Contains(out, test.key) || strings.Count(out, fmt.Sprintf("hex(c5) = '%X'", value)) != test.n {
			t.Errorf("%s: %s", m.Agg, out)
		}
		if m.Agg == "ratio" && !strings.Contains(out, "nullif(sum(") {
			t.Fatal(out)
		}
	}
}
