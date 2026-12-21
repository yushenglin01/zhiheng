package server

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"gorm.io/gorm"
	"zhiheng/internal/core"
	"zhiheng/internal/planning"
)

func requestCapacity(opts []planChoice) int {
	n := len(opts)
	for _, o := range opts {
		if len(o.Groups) > 0 {
			n++
		}
	}
	return min(8, n)
}
func bindingCapacity(opts []planBinding) int {
	n := len(opts)
	for _, o := range opts {
		if len(o.Groups) > 0 {
			n++
		}
	}
	return min(8, n)
}

func (a *App) allowGroups(tx *gorm.DB, u core.Actor, d AgentRun, groups []string) error {
	if len(groups) == 0 {
		return nil
	}
	if d.Kind != "data" || d.SourceID == nil {
		return core.Bad("只有问数任务可根据结果追加分组")
	}
	scoped, e := delegatedIdentity(u, d.AgentID, "ai:plan:run")
	if e != nil {
		return e
	}
	who, e := agentIdentity(scoped, d.AgentID, "data")
	if e != nil {
		return e
	}
	live, e := loadActive(tx, *d.SourceID, who)
	if e != nil {
		return e
	}
	for _, k := range groups {
		if _, ok := live.spec.Dimension(k); k != "day" && !ok {
			return core.Denied
		}
	}
	return nil
}

// Use at most ten already-visible rows. Ties follow the stored row order.
// An existing predicate must never be dropped to make room for a new one.
func refinement(r core.Result, groups []string) *planning.Refinement {
	if r.Plan.FilterBy != "" || r.Plan.Group == "" || r.Plan.Group == "day" || len(r.Plan.Metrics) == 0 {
		return nil
	}
	cfg := &planning.Refinement{}
	for _, k := range groups {
		if k != r.Plan.Group {
			cfg.Groups = append(cfg.Groups, k)
		}
	}
	values := map[int]float64{}
	for i, row := range r.Rows[:min(10, len(r.Rows))] {
		label, ok := row[r.Plan.Group].(string)
		if !ok || !core.Text(label, 120) {
			continue
		}
		val, err := strconv.ParseFloat(fmt.Sprint(row[r.Plan.Metrics[0]]), 64)
		if err != nil {
			continue
		}
		values[i+1] = val
		cfg.Rows = append(cfg.Rows, i+1)
	}
	if len(cfg.Rows) == 0 || len(cfg.Groups) == 0 {
		return nil
	}
	slices.SortStableFunc(cfg.Rows, func(a, b int) int { return cmp.Compare(values[b], values[a]) })
	return cfg
}
func drillPreview(r core.Result) string {
	rows := []any{}
	if len(r.Plan.Metrics) == 0 || r.Plan.Group == "" {
		return ""
	}
	for i, row := range r.Rows[:min(len(r.Rows), 10)] {
		rows = append(rows, []any{i + 1, row[r.Plan.Group], row[r.Plan.Metrics[0]]})
	}
	return core.JSON(rows)
}

func (b *board) bindDrill(tx *gorm.DB, u core.Actor, s *workStep, d *AgentRun) error {
	if b.Kind != "plan" || b.Planning == nil || s.Option < 1 || s.Option > len(b.Planning.Options) || s.PlanRole != "action" || len(s.Task.Needs) != 1 || !slices.Contains(b.Planning.Options[s.Option-1].Groups, s.Drill.Group) {
		return core.Denied
	}
	i := s.Task.Needs[0] - 1
	if i < 0 || i >= len(b.Steps) {
		return core.Conflict
	}
	prev := b.Steps[i]
	if prev.Option != s.Option || prev.PlanRole != "action" || prev.State != "accepted" || prev.Drill != nil || prev.JobID < 1 {
		return core.Denied
	}
	d.PreviousID = &prev.JobID
	d.BoardID = &b.ID
	d.DrillGroup = s.Drill.Group
	d.DrillRow = s.Drill.Row
	who, e := agentIdentity(u, d.AgentID, "data")
	if e != nil {
		return e
	}
	_, e = drillQuery(tx, who, *d)
	return e
}

func drillQuery(db *gorm.DB, u core.Actor, d AgentRun) (core.Plan, error) {
	var p core.Plan
	if d.Kind != "data" || d.Delegation != "ai:plan:run" || d.BoardID == nil || d.PlanRole != "action" || d.PreviousID == nil || d.SourceID == nil || d.ReleaseID == nil || d.DrillRow < 1 || d.DrillGroup == "" {
		return p, core.Denied
	}
	prior, e := previousRun(db, d, *d.PreviousID)
	if e != nil {
		return p, e
	}
	var out aiAnswer
	if prior.DrillRow != 0 || prior.PlanRole != "action" || json.Unmarshal([]byte(prior.Output), &out) != nil || out.Result == nil {
		return p, core.Conflict
	}
	r := out.Result
	live, e := loadActive(db, *d.SourceID, u)
	if e != nil {
		return p, e
	}
	if live.release.ID != *d.ReleaseID || r.Version != *d.ReleaseID || r.Plan.Source != *d.SourceID {
		return p, core.Conflict
	}
	if _, err := live.raw.Bind(u, r.Plan, ""); err != nil {
		return p, err
	}
	ref := refinement(*r, []string{d.DrillGroup})
	if ref == nil || !slices.Contains(ref.Rows, d.DrillRow) {
		return p, core.Denied
	}
	p = r.Plan
	p.FilterBy, p.FilterValue = p.Group, r.Rows[d.DrillRow-1][p.Group].(string)
	p.Group = d.DrillGroup
	_, e = live.raw.Bind(u, p, "")
	return p, e
}
