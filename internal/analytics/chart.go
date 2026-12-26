package analytics

import (
	"math/big"
	"slices"
	"zhiheng/internal/core"
)

type Recommendation struct {
	Chart
	Reason  string   `json:"reason"`
	Allowed []string `json:"allowed"`
}

// Don't draw composition charts for ratios, overlapping distinct counts,
// negative series, missing values, or totals inconsistent with the slices.
func Recommend(group string, metrics []core.Metric, rows []core.Row, total core.Row, charts []Chart) Recommendation {
	preferred := Chart{Group: group, Kind: "auto"}
	if len(metrics) > 0 {
		preferred.Metric = metrics[0].Key
	}
	for _, c := range charts {
		if c.Group == group {
			preferred = c
		}
	}
	rec := Recommendation{Chart: preferred, Allowed: []string{"table"}}
	var metric core.Metric
	for _, m := range metrics {
		if m.Key == preferred.Metric {
			metric = m
		}
	}
	positive := true
	sum := new(big.Rat)
	n := 0
	for _, r := range rows {
		v := rat(r[metric.Key])
		if v == nil || v.Sign() < 0 {
			positive = false
		}
		if v != nil {
			n++
			sum.Add(sum, v)
		}
	}
	all := rat(total[metric.Key])
	canSplit := group != "day" && len(rows) > 1 && len(rows) <= 6 && positive && sum.Sign() > 0 && all != nil && sum.FloatString(8) == all.FloatString(8) &&
		metric.Unit != "%" && slices.Contains([]string{"sum", "count", "difference"}, metric.Agg)
	rec.Kind = "table"
	rec.Reason = "分组较多或可计算值不足，保留完整明细"
	if group == "day" && n >= 2 {
		rec.Allowed = append(rec.Allowed, "line")
		rec.Kind, rec.Reason = "line", "按日期排列，缺失值保留断点"
	}
	if n > 0 && len(rows) <= 60 {
		rec.Allowed = append(rec.Allowed, "bar")
		if rec.Kind == "table" {
			rec.Kind, rec.Reason = "bar", "按数值比较各组，正负值共用零点"
		}
	}
	if canSplit {
		rec.Allowed = append(rec.Allowed, "donut")
		if len(rows) <= 4 {
			rec.Kind, rec.Reason = "donut", "各组非负且可加总，适合显示构成"
		}
	}
	if preferred.Kind != "auto" {
		if slices.Contains(rec.Allowed, preferred.Kind) {
			rec.Kind = preferred.Kind
			rec.Reason = "已按看板设置展示"
		} else {
			rec.Reason = "原图形不适用于当前数据，已自动调整"
		}
	}
	return rec
}
