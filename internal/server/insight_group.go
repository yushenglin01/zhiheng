package server

import (
	"fmt"
	"slices"

	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
)

type groupRequest struct {
	analysisRequest
	Group      string `json:"group"`
	Position   int    `json:"position"`
	ReviewKey  string `json:"reviewKey"`
	ModelScope bool   `json:"modelScope"`
}

// Resolve a one-based position against the freshly authorized preview.
// The caller cannot supply a filter value, a different query or SQL.
func (q groupRequest) selected(report analysisReport) (analytics.Driver, error) {
	if q.ReviewKey == "" || q.ReviewKey != report.reviewKey() {
		return analytics.Driver{}, core.Conflict
	}
	for _, b := range report.Insight.Drivers {
		if b.Key == q.Group && q.Position > 0 && q.Position <= len(b.Rows) {
			d := b.Rows[q.Position-1]
			if d.Presence == "both" && d.Current != nil && d.Previous != nil && core.Text(d.Label, 120) {
				return d, nil
			}
		}
	}
	return analytics.Driver{}, core.Bad("请选择两期均有有效值的单个分组")
}

func (a *App) checkAnalysisGroup(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var q groupRequest
	if err := r.BindJSON(&q); err != nil {
		return nil, err
	}
	if len(q.Sources) == 0 || q.Position < 1 || q.Position > 8 || q.ReviewKey == "" {
		return nil, core.Bad("请先查看经营分析并选择单个分组")
	}
	var actions []string
	if q.ModelScope {
		actions = append(actions, "bi:ask:execute")
	}
	v, err := prepareAnalysis(r.DB, r.Actor, r.ID(), q.analysisRequest, actions...)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(v.GroupKeys, q.Group) {
		return nil, core.Bad("请在未筛选的看板中选择可见的公共维度")
	}
	base, err := a.inspectPlan(r.Ctx(), r.DB, v, q.Policy)
	if err != nil {
		return nil, err
	}
	d, err := q.selected(base)
	if err != nil {
		return nil, err
	}
	p := v.Plan
	p.FilterBy, p.FilterValue = q.Group, d.Label
	data, err := a.evaluatePlan(r.Ctx(), r.DB, v.User, v.User, p)
	if err != nil {
		return nil, err
	}
	res := data.Result
	i, err := analytics.Diagnose(data.Plan, data.Dimensions, res.Result, res.Extra, res.Previous, data.Checks, nil, q.Policy)
	if err != nil {
		return nil, err
	}
	if !d.Matches(i.Main) || len(i.Evidence) == 0 || i.Scope != base.Insight.Scope {
		return nil, core.Fail(409, "分组复算无法与原结果对齐，请检查数据完整性并刷新看板")
	}
	others := slices.DeleteFunc(i.Drivers, func(b analytics.Breakdown) bool { return b.Key == q.Group })
	if err = freshAnalysis(r.DB, v, r.ID(), q.Generation); err != nil {
		return nil, err
	}
	// No rules, task assignment or GPT call. A dashboard-wide target may
	// be meaningless at the scale of just one group.
	return obj{"label": d.Label, "scope": i.Scope, "main": i.Main, "drivers": others},
		r.Audit(r.DB, "dashboard.analysis.group", fmt.Sprintf("#%d v%d %s", r.ID(), q.Generation, q.Group))
}
