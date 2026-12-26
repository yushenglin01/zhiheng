package server

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
)

// Keep the ordinary Result at the root so existing single-query inboxes keep
// working. Only new reports opt in to the additional sections.
type reportResult struct {
	core.Result
	Layout   *agent.ReportLayout `json:"layout,omitempty"`
	Extra    []core.Result       `json:"extra,omitempty"`
	Previous []core.Result       `json:"previous,omitempty"`
	Insights []string            `json:"insights,omitempty"`
	Changes  map[string]string   `json:"changes,omitempty"`
}
type savedQuery struct {
	core.Plan
	Layout *agent.ReportLayout `json:"layout,omitempty"`
}

func sameRows(a, b *core.RowFilter) bool {
	if a == nil || b == nil {
		return false
	}
	if a.All || b.All {
		return a.All == b.All
	}
	if a.Self != b.Self || len(a.Depts) != len(b.Depts) {
		return false
	}
	for _, v := range a.Depts {
		if !slices.Contains(b.Depts, v) {
			return false
		}
	}
	return true
}

// Combining a dimension from a narrower grant with a broad total gives
// misleading numbers. Authorize each full plan, and require equal row scopes.
func bindReport(s core.Spec, u core.Actor, p core.Plan, l *agent.ReportLayout) error {
	groups, e := l.Groups(p)
	if e != nil {
		return e
	}
	var first *core.RowFilter
	if l != nil && !slices.Contains(groups, "day") {
		groups = append(groups, "day")
	}
	for _, g := range groups {
		p.Group = g
		actor, err := s.Bind(u, p, "")
		if err != nil {
			return err
		}
		if first != nil && !sameRows(first, actor.Filter) {
			return core.Fail(403, "各分组的数据权限范围不一致，请拆分报表")
		}
		first = actor.Filter
	}
	return nil
}
func preceding(p core.Plan) core.Plan {
	begin, _ := time.Parse(time.DateOnly, p.From)
	end, _ := time.Parse(time.DateOnly, p.To)
	days := 1 + int(end.Sub(begin)/(24*time.Hour))
	p.From = begin.AddDate(0, 0, -days).Format(time.DateOnly)
	p.To = begin.AddDate(0, 0, -1).Format(time.DateOnly)
	return p
}
func covered(p core.Plan, day core.Result) error {
	seen := map[string]bool{}
	for _, row := range day.Rows {
		if dt, ok := row["day"].(string); ok {
			seen[dt] = true
		}
	}
	start, _ := time.Parse(time.DateOnly, p.From)
	end, _ := time.Parse(time.DateOnly, p.To)
	for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
		if !seen[d.Format(time.DateOnly)] {
			return core.Fail(409, "当前范围缺少 "+d.Format(time.DateOnly)+" 的记录，请确认数据是否到齐或调整日期")
		}
	}
	return nil
}
func (a *App) runReportSections(ctx context.Context, actor core.Actor, v current, p core.Plan, layout *agent.ReportLayout) (reportResult, error) {
	var out reportResult
	if err := bindReport(v.raw, actor, p, layout); err != nil {
		return out, err
	}
	if layout == nil {
		r, e := a.execute(ctx, actor, p, v.release.ID)
		return reportResult{Result: r}, e
	}
	groups, _ := layout.Groups(p)
	periods := []core.Plan{p}
	if layout.Compare {
		periods = append(periods, preceding(p))
	}
	for _, period := range periods {
		if period.From < v.release.StartDay || period.To > v.release.EndDay {
			return out, core.Fail(409, fmt.Sprintf("报表需要 %s 至 %s 的数据，当前快照覆盖 %s 至 %s。请调整日期或补齐数据", period.From, period.To, v.release.StartDay, v.release.EndDay))
		}
	}
	out.Layout = layout
	for i, period := range periods {
		check := period
		check.Group = "day"
		days, e := a.execute(ctx, actor, check, v.release.ID)
		if e != nil {
			return out, e
		}
		if e = covered(period, days); e != nil {
			return out, e
		}
		for j, g := range groups {
			r := days
			if g != "day" {
				period.Group = g
				r, e = a.execute(ctx, actor, period, v.release.ID)
				if e != nil {
					return out, e
				}
			}
			if r.Limited {
				return out, core.Bad("报表分组超过 500 行，请缩小统计范围")
			}
			if i > 0 {
				out.Previous = append(out.Previous, r)
			} else if j == 0 {
				out.Result = r
			} else {
				out.Extra = append(out.Extra, r)
			}
		}
	}
	out.Changes = reportChanges(out)
	out.Insights = reportInsights(out, v.spec.Dimensions...)
	return out, nil
}

func reportNumber(v any) *big.Rat {
	if v == nil {
		return nil
	}
	n, ok := new(big.Rat).SetString(fmt.Sprint(v))
	if !ok {
		return nil
	}
	return n
}
func displayAmount(n *big.Rat) string {
	if n == nil {
		return "—"
	}
	v := strings.TrimRight(strings.TrimRight(n.FloatString(2), "0"), ".")
	if v == "-0" || v == "0" && n.Sign() != 0 {
		return strings.TrimRight(strings.TrimRight(n.FloatString(8), "0"), ".")
	}
	return v
}
func reportChanges(out reportResult) map[string]string {
	if len(out.Previous) == 0 {
		return nil
	}
	deltas := map[string]string{}
	for _, m := range out.Metrics {
		now, old := reportNumber(out.Total[m.Key]), reportNumber(out.Previous[0].Total[m.Key])
		if now != nil && old != nil {
			deltas[m.Key] = displayAmount(new(big.Rat).Sub(now, old))
		}
	}
	return deltas
}
func reportInsights(out reportResult, dimensions ...core.Dimension) []string {
	// All amounts, directions and changes are derived from Rill, never from
	// model prose. Ratios use percentage points rather than relative change.
	notes := []string{}
	for _, m := range out.Metrics {
		now := reportNumber(out.Total[m.Key])
		if now == nil {
			notes = append(notes, m.Name+" 暂无可计算值")
			continue
		}
		line := m.Name + " " + displayAmount(now) + m.Unit
		if len(out.Previous) > 0 {
			old := reportNumber(out.Previous[0].Total[m.Key])
			if old == nil {
				line += "，前期无可比值"
			} else {
				delta := new(big.Rat).Sub(now, old)
				unit := m.Unit
				if unit == "%" {
					unit = " 个百分点"
				}
				switch delta.Sign() {
				case 0:
					line += "，与前期持平"
				case 1:
					line += "，较前期增加 " + displayAmount(delta) + unit
				case -1:
					line += "，较前期减少 " + displayAmount(delta.Abs(delta)) + unit
				}
			}
		}
		notes = append(notes, line)
	}
	if len(out.Previous) == 0 || len(out.Metrics) == 0 {
		return notes
	}
	for i, r := range append([]core.Result{out.Result}, out.Extra...) {
		group := r.Plan.Group
		if group == "" || group == "day" || i >= len(out.Previous) {
			continue
		}
		idx := slices.IndexFunc(r.Metrics, func(m core.Metric) bool {
			return m.Unit != "%" && slices.Contains([]string{"sum", "count", "difference"}, m.Agg)
		})
		if idx < 0 {
			continue
		}
		metric := r.Metrics[idx]
		prev := map[string]*big.Rat{}
		for _, row := range out.Previous[i].Rows {
			if k, ok := row[group].(string); ok {
				prev[k] = reportNumber(row[metric.Key])
			}
		}
		labels := []string{}
		mixed := false
		largest := new(big.Rat)
		for _, row := range r.Rows {
			k, ok := row[group].(string)
			now, old := reportNumber(row[metric.Key]), prev[k]
			if !ok || now == nil || old == nil || !core.Text(k, 80) {
				continue
			}
			diff := new(big.Rat).Sub(now, old)
			if diff.Sign() == 0 {
				continue
			}
			switch new(big.Rat).Abs(diff).Cmp(new(big.Rat).Abs(largest)) {
			case 1:
				largest = diff
				labels = []string{k}
				mixed = false
			case 0:
				labels = append(labels, k)
				mixed = mixed || diff.Sign() != largest.Sign()
			}
		}
		if len(labels) > 0 {
			direction := "增加"
			if largest.Sign() < 0 {
				direction = "减少"
			}
			label := "「" + strings.Join(labels[:min(len(labels), 3)], "」「") + "」"
			if len(labels) > 3 {
				label += fmt.Sprintf("等 %d 组", len(labels))
			}
			if len(labels) > 1 {
				direction = "均" + direction
				if mixed {
					direction = "变化绝对值均为"
				}
			}
			scope := "分组"
			for _, dim := range dimensions {
				if dim.Key == group {
					scope = dim.Name
					break
				}
			}
			notes = append(notes, "两期均有记录的"+scope+"中，"+label+"的"+metric.Name+"变化最大，"+direction+" "+displayAmount(largest.Abs(largest))+metric.Unit+"。")
		}
	}
	return notes
}

func (a *App) composeReport(r *request) (any, error) {
	var req struct {
		biSelection
		Source   int64             `json:"sourceId"`
		Version  int64             `json:"version"`
		Question string            `json:"question"`
		Answers  map[string]string `json:"answers"`
	}
	if r.Token != nil || !r.Actor.Can("bi:ask:execute") || !r.Actor.Can("bi:query:execute") {
		return nil, core.Denied
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	req.Question = strings.TrimSpace(req.Question)
	if !core.Text(req.Question, 700) {
		return nil, core.Bad("请用 700 字以内的单行文字描述报表")
	}
	if !a.limiter.Take("bi.compose:"+r.Actor.Login, 15, time.Minute) {
		return nil, core.Fail(429, "生成报表过于频繁，请稍后重试")
	}
	if e := checkQuestionScope(r.Actor, req.Question); e != nil {
		return nil, e
	}
	// Only roles that grant report generation AND asking may contribute
	// fields or rows. Never combine two separate grants for this action.
	actor, e := biIdentity(r.Actor, "bi:report:create", "bi:ask:execute")
	if e != nil {
		return nil, e
	}
	v, e := loadActive(r.DB, req.Source, actor)
	if e != nil {
		return nil, e
	}
	if req.Version != v.release.ID {
		return nil, core.Conflict
	}
	terms, e := agent.ResolveTerms(req.Question, v.spec, req.Answers)
	if e != nil {
		return nil, e
	}
	if terms.Clarify != nil {
		return obj{"clarification": terms.Clarify, "version": req.Version}, freshQuery(r.DB, actor, req.Source, req.Version)
	}
	session, name, e := a.biSession(r, req.biSelection)
	if e != nil {
		return nil, e
	}
	ctx, stop := context.WithTimeout(r.Ctx(), 40*time.Second)
	defer stop()
	design, e := agent.DesignReport(ctx, session, agent.Input{Spec: v.spec, Source: req.Source, Today: time.Now().In(config.Shanghai)}, terms, v.release.StartDay, v.release.EndDay)
	if e != nil {
		return nil, e
	}
	out, e := a.runReportSections(r.Ctx(), actor, v, design.Plan, &design.Layout)
	if e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "report.compose", fmt.Sprintf("%s v%d · %s · %d 个视图", v.source.Name, v.release.ID, name, 1+len(out.Extra))); e != nil {
		return nil, e
	}
	return obj{"title": design.Title, "model": name, "result": out}, freshQuery(r.DB, actor, req.Source, req.Version)
}
func (a *App) exportComposition(r *request) (any, error) {
	var req struct {
		Version int64              `json:"version"`
		Title   string             `json:"title"`
		Query   core.Plan          `json:"query"`
		Layout  agent.ReportLayout `json:"layout"`
	}
	if r.Token != nil {
		return nil, core.Denied
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if !core.Text(req.Title, 60) || req.Version <= 0 {
		return nil, core.Bad("请确认报表名称和版本")
	}
	if !a.limiter.Take("bi.export:"+r.Actor.Login, 12, time.Minute) {
		return nil, core.Fail(429, "导出过于频繁")
	}
	actor, e := biIdentity(r.Actor, "bi:query:export", "bi:report:view")
	if e != nil {
		return nil, e
	}
	v, e := loadActive(r.DB, req.Query.Source, actor)
	if e != nil {
		return nil, e
	}
	if req.Version != v.release.ID {
		return nil, core.Conflict
	}
	// Recalculate under export grants. The browser submits neither figures
	// nor model text that could be mistaken for verified report data.
	out, e := a.runReportSections(r.Ctx(), actor, v, req.Query, &req.Layout)
	if e != nil {
		return nil, e
	}
	body, e := office.AnalyticsWorkbook(req.Title, v.spec.Dimensions, append([]core.Result{out.Result}, out.Extra...), out.Previous, out.Insights)
	if e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "report.compose.export", fmt.Sprintf("%s v%d", v.source.Name, v.release.ID)); e != nil {
		return nil, e
	}
	if e = freshQuery(r.DB, actor, v.source.ID, v.release.ID); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", "attachment; filename=zhiheng-report.xlsx")
	r.Data(200, office.ExcelType, body)
	return nil, nil
}

func biIdentity(actor core.Actor, action, other string) (core.Actor, error) {
	if actor.Access == nil || !actor.Can(action) || !actor.Can(other) || !actor.Can("bi:query:execute") {
		return actor, core.Denied
	}
	grants := []core.Grant{}
	for _, g := range actor.Access.Grants {
		if g.Has(action) && g.Has(other) && g.Has("bi:query:execute") {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 {
		return actor, core.Denied
	}
	var err error
	actor.Access, err = access.Compile(grants, actor.Access.Limits)
	actor.Action = action
	return actor, err
}
