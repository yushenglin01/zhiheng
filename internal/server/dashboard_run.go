package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/agent"
	"zhiheng/internal/analytics"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

type dashboardData struct {
	Delays     []sourceDelay              `json:"delays,omitempty"`
	Plan       analytics.Plan             `json:"plan"`
	Sources    []analytics.Source         `json:"sources"`
	Dimensions []core.Dimension           `json:"dimensions"`
	Result     reportResult               `json:"result"`
	Checks     []analytics.Proof          `json:"checks"`
	Charts     []analytics.Recommendation `json:"charts"`
	Choices    []analytics.Recommendation `json:"choices"`
}

func dashboardActor(r *request, action string, multi bool) (core.Actor, error) {
	if r.Token != nil {
		return core.Actor{}, core.Denied
	}
	return dashboardIdentity(r.Actor, action, multi)
}

func dashboardIdentity(actor core.Actor, action string, multi bool) (core.Actor, error) {
	u, e := biIdentity(actor, action, "bi:card:view")
	if e != nil {
		return u, e
	}
	if multi {
		u, e = biIdentity(u, action, "bi:pivot:execute")
	}
	return u, e
}

// Read a consistent set of release metadata in one statement. Neither the
// source connection, the draft nor the snapshot payload is needed here.
type dashboardRelease struct {
	Requested, SourceID, CurrentID     int64
	WarnHours, StopHours               int
	Name, Kind, Spec, StartDay, EndDay string
	AsOf                               time.Time
	Compatible                         bool
}
type dashboardCatalog map[int64]dashboardRelease

func readDashboardCatalog(db *gorm.DB, refs []analytics.Ref) (dashboardCatalog, error) {
	catalog := dashboardCatalog{}
	if len(refs) == 0 {
		return catalog, nil
	}
	ids, versions := make([]int64, len(refs)), make([]int64, len(refs))
	for i, ref := range refs {
		ids[i], versions[i] = ref.ID, ref.Version
	}
	var releases []dashboardRelease
	err := db.Table("releases requested").
		Select("requested.id AS requested, s.id AS source_id, s.current_id, s.name, s.kind, s.warn_hours, s.stop_hours, v.spec, v.start_day, v.end_day, b.created_at AS as_of, (v.spec = requested.spec) AS compatible").
		Joins("JOIN sources s ON s.id=requested.source_id JOIN releases v ON v.id=s.current_id AND v.source_id=s.id").
		Joins("JOIN snapshots b ON b.id=v.snapshot_id AND b.source_id=s.id").
		Where("s.id IN ? AND requested.id IN ? AND requested.phase='ready' AND v.phase='ready'", ids, versions).Scan(&releases).Error
	if err != nil {
		return nil, err
	}
	for _, v := range releases {
		catalog[v.Requested] = v
	}
	return catalog, nil
}

func dashboardSources(db *gorm.DB, u core.Actor, refs []analytics.Ref) ([]analytics.Source, []core.Spec, error) {
	if len(refs) < 1 || len(refs) > 4 {
		return nil, nil, core.Bad("请选择 1 到 4 个已发布的数据源")
	}
	catalog, e := readDashboardCatalog(db, refs)
	if e != nil {
		return nil, nil, e
	}
	return catalog.resolve(u, refs, false)
}

func (catalog dashboardCatalog) resolve(u core.Actor, refs []analytics.Ref, rebase bool) ([]analytics.Source, []core.Spec, error) {
	if len(refs) < 1 || len(refs) > 4 {
		return nil, nil, core.Bad("请选择 1 到 4 个已发布的数据源")
	}
	var sources []analytics.Source
	var versions []core.Spec
	for i, ref := range refs {
		if ref.ID < 1 || ref.Version < 1 || slices.ContainsFunc(refs[:i], func(o analytics.Ref) bool { return ref.ID == o.ID }) {
			return nil, nil, core.Bad("请选择不同的数据源并核对版本")
		}
		meta, ok := catalog[ref.Version]
		if !ok || meta.SourceID != ref.ID {
			return nil, nil, core.Conflict
		}
		var raw core.Spec
		if e := json.Unmarshal([]byte(meta.Spec), &raw); e != nil {
			return nil, nil, e
		}
		visible := raw.Catalog(u, ref.ID)
		if len(visible.Metrics) == 0 {
			return nil, nil, core.Denied
		}
		if ref.Version != meta.CurrentID {
			if !rebase {
				return nil, nil, core.Conflict
			}
			if !meta.Compatible {
				return nil, nil, core.Fail(409, "来源口径或权限已更改，请重新确认看板")
			}
		}
		ref.Version = meta.CurrentID
		sources = append(sources, analytics.Source{Ref: ref, Name: meta.Name, Kind: meta.Kind, From: meta.StartDay, To: meta.EndDay, AsOf: meta.AsOf, WarnHours: meta.WarnHours, StopHours: meta.StopHours, Spec: visible})
		versions = append(versions, raw)
	}
	return sources, versions, nil
}

// Check all participating versions in the same statement, including after
// a slow model call and immediately before returning a download.
func freshDashboard(db *gorm.DB, u core.Actor, sources []analytics.Source) error {
	if e := store.Fresh(db, u); e != nil {
		return e
	}
	ids := make([]int64, len(sources))
	for i, s := range sources {
		ids[i] = s.ID
	}
	var active []struct{ ID, CurrentID int64 }
	if e := db.Table("sources").Select("id,current_id").Where("id IN ?", ids).Find(&active).Error; e != nil {
		return e
	}
	for _, s := range sources {
		if !slices.ContainsFunc(active, func(v struct{ ID, CurrentID int64 }) bool { return v.ID == s.ID && v.CurrentID == s.Version }) {
			return core.Conflict
		}
	}
	return nil
}

func (a *App) designDashboard(r *request) (any, error) {
	var q struct {
		biSelection
		Question string            `json:"question"`
		Sources  []analytics.Ref   `json:"sources"`
		Answers  map[string]string `json:"answers"`
	}
	if e := r.BindJSON(&q); e != nil {
		return nil, e
	}
	u, e := dashboardActor(r, "bi:card:create", len(q.Sources) > 1)
	if e != nil {
		return nil, e
	}
	u, e = biIdentity(u, "bi:card:create", "bi:ask:execute")
	if e != nil {
		return nil, e
	}
	q.Question = strings.TrimSpace(q.Question)
	if !core.Text(q.Question, 700) {
		return nil, core.Bad("请用 700 字以内的单行文字描述看板")
	}
	if e = checkQuestionScope(r.Actor, q.Question); e != nil {
		return nil, e
	}
	if !a.limiter.Take("dashboard.design:"+u.Login, 12, time.Minute) {
		return nil, core.Fail(429, "生成看板过于频繁，请稍后重试")
	}
	ss, _, e := dashboardSources(r.DB, u, q.Sources)
	if e != nil {
		return nil, e
	}
	terms, e := agent.DashboardTerms(q.Question, ss, q.Answers)
	if e != nil {
		return nil, e
	}
	if terms.Clarify != nil {
		return obj{"clarification": terms.Clarify}, freshDashboard(r.DB, u, ss)
	}
	session, name, e := a.biSession(r, q.biSelection)
	if e != nil {
		return nil, e
	}
	ctx, stop := context.WithTimeout(r.Ctx(), 44*time.Second)
	defer stop()
	plan, e := agent.DesignDashboard(ctx, session, ss, terms, time.Now().In(config.Shanghai))
	if e != nil {
		return nil, e
	}
	if e = freshDashboard(r.DB, u, ss); e != nil {
		return nil, e
	}
	return obj{"plan": plan, "model": name}, r.Audit(r.DB, "dashboard.design", fmt.Sprintf("%s · %d 个来源 · %d 个指标", name, len(ss), len(plan.Metrics)+len(plan.Formulas)))
}

func scopeDashboard(b analytics.Binding, versions []core.Spec, u core.Actor) ([]core.Actor, error) {
	var actors []core.Actor
	for i, in := range b.Inputs {
		v := versions[i]
		if len(versions) == 1 {
			actor, e := v.Bind(u, in.Query, "")
			if e != nil {
				return nil, e
			}
			for _, key := range in.Fields {
				p := in.Query
				p.Group = key
				scoped, e := v.Bind(u, p, "")
				if e != nil {
					return nil, e
				}
				if !sameRows(actor.Filter, scoped.Filter) {
					return nil, core.Denied
				}
			}
			actors = append(actors, actor)
		} else {
			actor, e := v.BindGrain(u, in.Query, in.Fields)
			if e != nil {
				return nil, e
			}
			if i > 0 && !sameRows(actors[0].Filter, actor.Filter) {
				return nil, core.Fail(403, "数据源的可见部门范围不一致，请分开查看或联系管理员")
			}
			actors = append(actors, actor)
		}
	}
	return actors, nil
}

func (a *App) dashboardTable(ctx context.Context, b analytics.Binding, index int, v core.Spec, actor core.Actor) (analytics.Table, error) {
	table := analytics.Table{Views: map[string][]core.Row{}}
	in := b.Inputs[index]
	p := in.Query
	var e error
	if b.Sources[index].Lookup {
		table.Grain, e = a.Rill.Lookup(ctx, b.Sources[index].Version, actor, p, in.Fields)
		return table, e
	}
	if in.CheckAlias {
		// If A maps to B, filtering for B asks the source for A. Check B
		// separately, or a real B could be silently dropped by the filter.
		probe := p
		probe.FilterValue, probe.Group = b.FilterValue, "day"
		collisions, err := a.Rill.Query(ctx, b.Sources[index].Version, actor, probe)
		if err != nil {
			return table, err
		}
		if len(collisions) > 0 {
			return table, core.Bad("统一值与来源已有编码冲突，请调整映射后筛选")
		}
	}
	if len(b.Inputs) > 1 {
		table.Grain, e = a.Rill.Grain(ctx, b.Sources[index].Version, actor, p, in.Fields)
		if e != nil {
			return table, e
		}
	}
	rows, e := a.Rill.Query(ctx, b.Sources[index].Version, actor, p)
	if e != nil {
		return table, e
	}
	if len(rows) != 1 {
		return table, core.Bad("当前范围没有可汇总的数据")
	}
	table.Total = rows[0]
	for _, g := range b.Groups {
		p.Group = "day"
		if g != "day" {
			if _, lookup := b.Owners[g]; lookup {
				continue
			}
			for j, l := range b.Links {
				if g == analytics.Key(j) {
					p.Group = l.Fields[index]
				}
			}
		}
		scoped := actor
		if len(b.Inputs) == 1 {
			scoped, e = v.Bind(actor, p, "")
			if e != nil {
				return table, e
			}
		}
		rows, e = a.Rill.Query(ctx, b.Sources[index].Version, scoped, p)
		if e != nil {
			return table, e
		}
		if len(rows) > 500 {
			return table, core.Bad("单个视图超过 500 组，请缩小统计范围或隐藏高基数关联列")
		}
		table.Views[g] = rows
	}
	return table, nil
}
func (a *App) evaluateDashboard(r *request, u core.Actor, p analytics.Plan) (dashboardData, error) {
	return a.evaluatePlan(r.Ctx(), r.DB, r.Actor, u, p)
}

func (a *App) evaluatePlan(parent context.Context, db *gorm.DB, principal, u core.Actor, p analytics.Plan) (dashboardData, error) {
	return a.evaluateViews(parent, db, principal, u, p, false, &analysisTiming{})
}

// historyOnly changes the requested presentation after the complete plan has
// been validated and authorized. Keep all links, even hidden keys, in Grain.
func (a *App) evaluateViews(parent context.Context, db *gorm.DB, principal, u core.Actor, p analytics.Plan, historyOnly bool, timing *analysisTiming) (dashboardData, error) {
	var out dashboardData
	if len(core.JSON(p)) > 128<<10 {
		return out, core.Bad("看板定义过大，请减少编码映射")
	}
	if !a.limiter.Take("dashboard.run:"+u.Login, 36, time.Minute) {
		return out, core.Fail(429, "看板查询过于频繁，请稍后重试")
	}
	queued := time.Now()
	admissionErr := a.acquire(parent)
	timing.queue += time.Since(queued)
	if admissionErr != nil {
		return out, admissionErr
	}
	defer a.releaseSlot()
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	db = db.WithContext(ctx)
	ss, vs, e := dashboardSources(db, u, p.Sources)
	if e != nil {
		return out, e
	}
	b, e := analytics.Bind(p, ss)
	if e != nil {
		return out, e
	}
	actors, e := scopeDashboard(b, vs, u)
	if e != nil {
		return out, e
	}
	out = dashboardData{Plan: p.WithReleasedRates(vs), Sources: ss, Dimensions: b.Dimensions, Checks: []analytics.Proof{}}
	nameParts := []string{}
	asOf := ss[0].AsOf
	detailed := true
	for i, s := range ss {
		nameParts = append(nameParts, s.Name)
		ss[i].Fields = map[string]string{}
		for _, k := range b.Inputs[i].Fields {
			if d, ok := s.Spec.Dimension(k); ok {
				ss[i].Fields[k] = d.Name
			}
		}
		if s.AsOf.Before(asOf) {
			asOf = s.AsOf
		}
		detailed = detailed && principal.MayManage(s.ID, "data:source:preview") && principal.MayManage(s.ID, "data:metric:security")
	}
	if historyOnly {
		b.Groups = b.Groups[:1] // Bind always puts day first.
	}
	out.Result.Layout = &agent.ReportLayout{Compare: p.Compare, More: b.Groups[1:]}
	periods := []analytics.Plan{p}
	if p.Compare {
		periods = append(periods, p.Window(p.Days()))
	}
	start, end := analytics.CommonRange(ss)
	if periods[len(periods)-1].From < start || p.To > end {
		return out, core.Fail(409, fmt.Sprintf("本期和所选前期必须都在所有来源的共同范围 %s 至 %s 内", start, end))
	}
	reusable := map[int]analytics.Table{}
	for k, period := range periods {
		bound := b
		var err error
		if k > 0 {
			bound, err = analytics.Bind(period, ss)
			if err != nil {
				return out, err
			}
			bound.Groups = b.Groups
		}
		tables := make([]analytics.Table, len(ss))
		for j, v := range vs {
			if table, ok := reusable[j]; ok {
				tables[j] = table
				continue
			}
			started := time.Now()
			tables[j], err = a.dashboardTable(ctx, bound, j, v, actors[j])
			timing.fetch += time.Since(started)
			if err != nil {
				return out, err
			}
			if ss[j].Lookup {
				reusable[j] = tables[j]
			}
		}
		var result analytics.Result
		started := time.Now()
		if len(ss) > 1 {
			result, err = bound.Merge(tables, detailed)
			out.Checks = append(out.Checks, result.Proof)
		} else {
			result, err = bound.Single(tables[0])
		}
		timing.merge += time.Since(started)
		if err != nil {
			return out, err
		}
		for j, g := range b.Groups {
			q := core.Plan{Source: ss[0].ID, From: period.From, To: period.To, Group: g, FilterBy: b.FilterBy, FilterValue: b.FilterValue}
			for _, m := range b.Output {
				q.Metrics = append(q.Metrics, m.Key)
			}
			res := core.Result{Plan: q, Title: b.Title, SourceName: strings.Join(nameParts, " / "), Scope: actors[0].ScopeName(), AsOf: asOf, Version: ss[0].Version, Metrics: b.Output, Rows: result.Views[j], Total: result.Total}
			if k > 0 {
				out.Result.Previous = append(out.Result.Previous, res)
				continue
			}
			if j == 0 {
				out.Result.Result = res
			} else {
				out.Result.Extra = append(out.Result.Extra, res)
			}
			if historyOnly {
				continue
			}
			for _, m := range b.Output {
				natural := analytics.Chart{Group: g, Metric: m.Key, Kind: "auto"}
				out.Choices = append(out.Choices, analytics.Recommend(g, b.Output, res.Rows, result.Total, []analytics.Chart{natural}))
			}
			found := false
			for _, c := range b.Charts {
				if c.Group != g {
					continue
				}
				found = true
				out.Charts = append(out.Charts, analytics.Recommend(g, b.Output, res.Rows, result.Total, []analytics.Chart{c}))
			}
			if !found {
				out.Charts = append(out.Charts, analytics.Recommend(g, b.Output, res.Rows, result.Total, nil))
			}
		}
	}
	if historyOnly {
		return out, freshDashboard(db, u, ss)
	}
	out.Delays = sourceDelays(ss, time.Now())
	out.Result.Changes = reportChanges(out.Result)
	out.Result.Insights = reportInsights(out.Result, b.Dimensions...)
	return out, freshDashboard(db, u, ss)
}

func (a *App) runDashboard(r *request) (any, error)    { return a.readDashboard(r, false) }
func (a *App) exportDashboard(r *request) (any, error) { return a.readDashboard(r, true) }
func (a *App) readDashboard(r *request, export bool) (any, error) {
	var p analytics.Plan
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	code := "bi:card:view"
	if export {
		code = "bi:query:export"
	}
	actor, e := dashboardActor(r, code, len(p.Sources) > 1)
	if e != nil {
		return nil, e
	}
	out, e := a.evaluateDashboard(r, actor, p)
	if e != nil {
		return nil, e
	}
	action := "dashboard.run"
	if export {
		action = "dashboard.export"
	}
	if e = r.Audit(r.DB, action, fmt.Sprintf("%d 个来源 · %d 个视图 · %s 至 %s", len(p.Sources), len(out.Charts), p.From, p.To)); e != nil {
		return nil, e
	}
	if !export {
		return out, nil
	}
	res := out.Result
	lineage := []string{}
	for i, s := range out.Sources {
		lineage = append(lineage, fmt.Sprintf("%d. %s · %s · v%d · 快照 %s", i+1, s.Name, s.Kind, s.Version, s.AsOf.In(config.Shanghai).Format("2006-01-02 15:04")))
		if s.Lookup {
			lineage = append(lineage, fmt.Sprintf("来源 %d 为快照维表，按授权部门和指定业务键映射属性。两期共用该版本，不按业务日匹配。", i+1))
		}
	}
	if len(out.Sources) > 1 {
		lineage = append(lineage, "按日期、授权部门和公共业务键分别汇总后关联。比率按各自合计重新计算。")
		for _, l := range p.Links {
			names := []string{}
			for j, k := range l.Fields {
				if d, ok := out.Sources[j].Spec.Dimension(k); ok {
					names = append(names, fmt.Sprintf("%d. %s", j+1, d.Name))
				}
			}
			lineage = append(lineage, l.Name+" · "+strings.Join(names, " / "))
			for _, m := range l.Labels {
				lineage = append(lineage, fmt.Sprintf("%s · 来源 %d · %s → %s", l.Name, m.Source, m.From, m.To))
			}
		}
		for _, c := range out.Checks {
			if !c.Full {
				lineage = append(lineage, c.From+" 至 "+c.To+" 存在单侧分组，相应跨源计算留空。")
			}
			if !c.Hidden {
				lineage = append(lineage, fmt.Sprintf("%s 至 %s · %d / %d 组匹配 · 直接内连接预计 %d 行 · 多对多 %d 组", c.From, c.To, c.Matched, c.Keys, c.Direct, c.Multi))
			}
		}
	}
	body, e := office.AnalyticsWorkbook(p.Title, out.Dimensions, append([]core.Result{res.Result}, res.Extra...), res.Previous, res.Insights, lineage...)
	if e != nil {
		return nil, e
	}
	if e = freshDashboard(r.DB, actor, out.Sources); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", "attachment; filename=zhiheng-dashboard.xlsx")
	r.Data(200, office.ExcelType, body)
	return nil, nil
}
