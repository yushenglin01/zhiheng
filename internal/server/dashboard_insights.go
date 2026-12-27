package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/agent"
	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
)

// Interactive analysis shares one budget across admission, SQL, Rill, any
// history/drilldown and the model. Leave time for the 75s browser deadline.
const analysisTimeout = 68 * time.Second

func interactiveAnalysis(f endpoint) endpoint {
	return func(r *request) (any, error) {
		ctx, cancel := context.WithTimeout(r.Ctx(), analysisTimeout)
		defer cancel()
		original := r.Request
		defer func() { r.Request = original }()
		r.Request = original.WithContext(ctx)
		scoped := *r
		scoped.DB = r.DB.WithContext(ctx)
		out, err := f(&scoped)
		if err != nil && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return out, err
	}
}

type analysisRequest struct {
	Generation int64            `json:"generation"`
	Sources    []analytics.Ref  `json:"sources"`
	Policy     analytics.Policy `json:"policy"`
}
type analysisView struct {
	User      core.Actor
	Plan      analytics.Plan
	Sources   []analytics.Source
	Rolling   bool
	GroupKeys []string
}

// Aggregate current, comparison and history work. Do not include source
// names, row counts, model identifiers or business values in the header.
type analysisTiming struct {
	queue, fetch, merge, model time.Duration
}

func (m analysisTiming) header() string {
	ms := func(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
	return fmt.Sprintf("queue;dur=%.2f, fetch;dur=%.2f, merge;dur=%.2f, model;dur=%.2f",
		ms(m.queue), ms(m.fetch), ms(m.merge), ms(m.model))
}

type analysisReport struct {
	timing        analysisTiming
	Insight       analytics.Insight `json:"insight"`
	Sources       []analytics.Ref   `json:"sources"`
	AsOf          time.Time         `json:"asOf"`
	Model         string            `json:"model,omitempty"`
	Briefing      *agent.Briefing   `json:"briefing,omitempty"`
	Rebased       bool              `json:"rebased,omitempty"`
	ReviewKey     string            `json:"reviewKey,omitempty"`
	ReviewChanged bool              `json:"reviewChanged,omitempty"`
	GroupKeys     []string          `json:"groupKeys,omitempty"`
	ModelScope    bool              `json:"modelScope,omitempty"`
}

// The query and model roles may grant different rows. Only send the
// aggregate facts and notes the person had a chance to review. This is a
// presentation check, never a substitute for a fresh authorization check.
func (r analysisReport) reviewKey() string {
	i := r.Insight
	if len(i.Evidence) == 0 {
		return ""
	}
	payload := core.JSON([]any{r.Sources, i.Policy, i.Scope, i.From, i.To, i.PriorFrom, i.PriorTo, i.Evidence, i.Notes, i.Drivers})
	return fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
}

// Keep all required actions on a single grant. A broad query role may not
// donate extra rows to a narrower model, report or task permission.
func analysisIdentity(actor core.Actor, multi bool, actions ...string) (core.Actor, error) {
	u, err := dashboardIdentity(actor, "bi:card:view", multi)
	for _, action := range actions {
		if err != nil {
			break
		}
		u, err = biIdentity(u, "bi:card:view", action)
	}
	return u, err
}
func prepareAnalysis(db *gorm.DB, principal core.Actor, id int64, req analysisRequest, actions ...string) (analysisView, error) {
	var out analysisView
	var row personalDashboard
	if err := mine(db, principal).First(&row, id).Error; err != nil {
		return out, err
	}
	var p analytics.Plan
	if req.Generation != row.Generation || json.Unmarshal([]byte(row.Definition), &p) != nil || len(p.Sources) > 4 {
		return out, core.Conflict
	}
	u, err := analysisIdentity(principal, len(p.Sources) > 1, actions...)
	if err != nil {
		return out, err
	}
	catalog, err := readDashboardCatalog(db, p.Sources)
	if err != nil {
		return out, err
	}
	p, ss, err := resolveDashboard(u, row, p, catalog)
	if err != nil {
		return out, err
	}
	// Only the background monitor may advance over compatible releases.
	if req.Sources != nil && !slices.Equal(req.Sources, p.Sources) {
		return out, core.Conflict
	}
	first, _ := analytics.CommonRange(ss)
	p.Compare = p.Window(p.Days()).From >= first
	b, err := analytics.Bind(p, ss)
	if err != nil {
		return out, err
	}
	if _, err = req.Policy.Validate(b.Output); err != nil {
		return out, err
	}
	return analysisView{User: u, Rolling: row.Rolling, Plan: p, Sources: ss, GroupKeys: groupKeys(b)}, nil
}

// Only a visible dimension present on all fact sources can be pushed
// down as a group filter. Never replace a saved filter to drill down.
func groupKeys(b analytics.Binding) []string {
	if !b.Compare || b.FilterBy != "" || len(b.Groups) < 3 { // day plus two dimensions
		return nil
	}
	var keys []string
	for _, j := range b.Shared {
		if !b.Links[j].Hidden {
			keys = append(keys, analytics.Key(j))
		}
	}
	return keys
}

func freshAnalysis(db *gorm.DB, v analysisView, id, generation int64) error {
	var n int64
	if err := mine(db, v.User).Model(&personalDashboard{}).Where("id=? AND generation=?", id, generation).Count(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return core.Conflict
	}
	return freshDashboard(db, v.User, v.Sources)
}

// Short windows can still use the preceding daily history. Never read past
// the selected end date, even when the source has a newer snapshot.
func historyPlan(p analytics.Plan, first string) (analytics.Plan, bool) {
	start, _ := time.Parse(time.DateOnly, p.To)
	before, _ := time.Parse(time.DateOnly, p.From)
	if p.Compare {
		before = before.AddDate(0, 0, -p.Days())
	}
	p.From = max(first, start.AddDate(0, 0, -27).Format(time.DateOnly))
	p.To = before.AddDate(0, 0, -1).Format(time.DateOnly)
	p.Compare = false
	return p, p.From <= p.To
}
func (a *App) inspectPlan(ctx context.Context, db *gorm.DB, v analysisView, policy analytics.Policy) (analysisReport, error) {
	var out analysisReport
	p := v.Plan
	data, err := a.evaluateViews(ctx, db, v.User, v.User, p, false, &out.timing)
	if err != nil {
		return out, err
	}
	first, _ := analytics.CommonRange(data.Sources)
	var older []core.Row
	incomplete := func(c analytics.Proof) bool { return !c.Full }
	missed := false
	if h, ok := historyPlan(p, first); ok && !slices.ContainsFunc(data.Checks, incomplete) {
		d, e := a.evaluateViews(ctx, db, v.User, v.User, h, true, &out.timing)
		if e != nil {
			code, _ := core.Public(e)
			if code != 409 && code != 400 {
				return out, e
			}
			missed = true
		} else if slices.ContainsFunc(d.Checks, incomplete) {
			missed = true
		} else {
			older = d.Result.Rows
		}
	}
	r := data.Result
	i, err := analytics.Diagnose(data.Plan, data.Dimensions, r.Result, r.Extra, r.Previous, data.Checks, older, policy)
	if err != nil {
		return out, err
	}
	if missed {
		i.Notes = append(i.Notes, "更早的日期无法完整核对，仅使用看板及可用前期的日值")
	}
	out.Insight, out.Sources, out.AsOf = i, p.Sources, r.AsOf
	return out, freshDashboard(db, v.User, data.Sources)
}

func (a *App) analyzeDashboard(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var req struct {
		analysisRequest
		biSelection
		Explain   bool   `json:"explain"`
		ReviewKey string `json:"reviewKey"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if len(req.Sources) == 0 {
		return nil, core.Conflict
	}
	actions := []string{}
	if req.Explain {
		actions = append(actions, "bi:ask:execute")
	}
	v, e := prepareAnalysis(r.DB, r.Actor, r.ID(), req.analysisRequest, actions...)
	if e != nil {
		return nil, e
	}
	var session modelSession
	var name string
	if req.Explain {
		if !a.limiter.Take("dashboard.explain:"+r.Actor.Login, 10, time.Minute) {
			return nil, core.Fail(429, "解读请求过于频繁，请稍后再试")
		}
		session, name, e = a.biSession(r, req.biSelection)
		if e != nil {
			return nil, e
		}
	}
	out, e := a.inspectPlan(r.Ctx(), r.DB, v, req.Policy)
	defer func() { r.Header("Server-Timing", out.timing.header()) }()
	if e != nil {
		return nil, e
	}
	action := "dashboard.analyze"
	out.ReviewKey = out.reviewKey()
	out.GroupKeys, out.ModelScope = v.GroupKeys, req.Explain
	if req.Explain {
		if e = freshAnalysis(r.DB, v, r.ID(), req.Generation); e != nil {
			return nil, e
		}
		if out.ReviewKey == "" || req.ReviewKey != out.ReviewKey {
			out.ReviewChanged = true
			return out, r.Audit(r.DB, "dashboard.explain.preview", fmt.Sprintf("#%d v%d", r.ID(), req.Generation))
		}
		brief, err := out.interpret(r.Ctx(), session)
		if err != nil {
			return nil, err
		}
		out.Model, out.Briefing = name, &brief
		action = "dashboard.explain"
	}
	if e = freshAnalysis(r.DB, v, r.ID(), req.Generation); e != nil {
		return nil, e
	}
	return out, r.Audit(r.DB, action, fmt.Sprintf("#%d v%d %s", r.ID(), req.Generation, name))
}

func (out *analysisReport) interpret(parent context.Context, model agent.ChatProvider) (agent.Briefing, error) {
	ctx, cancel := context.WithTimeout(parent, 44*time.Second)
	defer cancel()
	start := time.Now()
	brief, err := agent.Interpret(ctx, model, out.Insight)
	out.timing.model = time.Since(start)
	return brief, err
}

func (a *App) exportAnalysis(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var req analysisRequest
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if len(req.Sources) == 0 {
		return nil, core.Conflict
	}
	v, e := prepareAnalysis(r.DB, r.Actor, r.ID(), req, "bi:query:export")
	if e != nil {
		return nil, e
	}
	report, e := a.inspectPlan(r.Ctx(), r.DB, v, req.Policy)
	if e != nil {
		return nil, e
	}
	body, e := office.InsightWorkbook(v.Plan, v.Sources, report.Insight)
	if e != nil {
		return nil, e
	}
	if e = freshAnalysis(r.DB, v, r.ID(), req.Generation); e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "dashboard.analysis.export", fmt.Sprintf("#%d v%d", r.ID(), req.Generation)); e != nil {
		return nil, e
	}
	r.Header("Content-Disposition", "attachment; filename=zhiheng-insight.xlsx")
	r.Data(200, office.ExcelType, body)
	return nil, nil
}
