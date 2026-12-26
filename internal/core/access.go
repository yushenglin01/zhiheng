package core

import (
	"fmt"
	"slices"
	"strings"
)

// A nil field list allows all fields up to the role's clearance; [] allows none.
// Limits on a subject only intersect grants, never confer new privileges.
type SourceRule struct {
	ID         int64    `json:"id"`
	Metrics    []string `json:"metrics"`
	Dimensions []string `json:"dimensions"`
}
type Limits struct {
	Selected  bool         `json:"selected"`
	Sources   []SourceRule `json:"sources"`
	Documents []int64      `json:"documents"`
	Agents    []int64      `json:"agents"`
}
type Grant struct {
	Code        string   `json:"code,omitempty"`
	Codes       []string `json:"codes"`
	Scope       string   `json:"scope"`
	Clearance   string   `json:"clearance"`
	Departments []string `json:"departments"`
	Limits
}
type Authorization struct {
	Grants []Grant
	Codes  []string
	Limits Limits
	Check  func(string) bool
}
type RowFilter struct {
	All, Self     bool
	Depts, Fields []string
}

func (u Actor) Can(code string) bool {
	return u.Active && !u.MustChange && u.Access != nil && u.Access.Check != nil && u.Access.Check(code)
}
func (u Actor) WithAction(code string) Actor { u.Action = code; return u }
func (g Grant) Has(code string) bool         { return slices.Contains(g.Codes, code) }
func (l Limits) Match(id int64) (SourceRule, bool) {
	if !l.Selected {
		return SourceRule{ID: id}, true
	}
	for _, r := range l.Sources {
		if r.ID == id {
			return r, true
		}
	}
	return SourceRule{}, false
}
func (u Actor) MayManage(id int64, action string) bool {
	if !u.Can(action) {
		return false
	}
	if _, ok := u.Access.Limits.Match(id); !ok {
		return false
	}
	for _, g := range u.Access.Grants {
		if _, ok := g.Match(id); ok && g.Has(action) {
			return true
		}
	}
	return false
}
func (u Actor) ScopeName() string {
	if u.Admin() {
		return "全部部门"
	}
	if u.Filter != nil && u.Filter.All {
		return "全部授权部门"
	}
	if f := u.Filter; f != nil {
		if f.Self && len(f.Depts) == 0 {
			return "仅本人"
		}
		if f.Self {
			return fmt.Sprintf("本人和 %d 个授权部门", len(f.Depts))
		}
		if len(f.Depts) == 1 {
			return f.Depts[0]
		}
		if len(f.Depts) > 1 {
			return fmt.Sprintf("%d 个授权部门", len(f.Depts))
		}
	}
	return u.Dept
}
func inList[T comparable](xs []T, x T) bool { return xs == nil || slices.Contains(xs, x) }
func (g Grant) Allows(level string) bool {
	return Level(level) && Level(g.Clearance) && (level == "member" || level == g.Clearance || g.Clearance == "admin")
}
func (g Grant) Rows(u Actor, s Spec) RowFilter {
	if u.Admin() {
		return RowFilter{All: true}
	}
	if s.Audience == "admin" {
		return RowFilter{}
	}
	f := RowFilter{}
	switch g.Scope {
	case "all":
		if s.Audience == "" {
			f.All = true
		} else {
			f.Depts = slices.Clone(s.Departments)
		}
	case "self":
		f.Self = s.Owner != "" && (s.Audience == "" || slices.Contains(s.Departments, u.Dept))
	case "department":
		if s.Audience == "" || slices.Contains(s.Departments, u.Dept) {
			f.Depts = []string{u.Dept}
		}
	case "tree", "selected":
		for _, d := range g.Departments {
			if s.Audience == "" || slices.Contains(s.Departments, d) {
				f.Depts = append(f.Depts, d)
			}
		}
	}
	return f
}
func (f RowFilter) Empty() bool { return !f.All && !f.Self && len(f.Depts) == 0 }
func (f *RowFilter) Union(other RowFilter) {
	f.All = f.All || other.All
	f.Self = f.Self || other.Self
	for _, d := range other.Depts {
		if !slices.Contains(f.Depts, d) {
			f.Depts = append(f.Depts, d)
		}
	}
}
func (f RowFilter) Encoded() string {
	var b strings.Builder
	b.WriteString("|")
	for _, v := range f.Depts {
		fmt.Fprintf(&b, "%X|", "D"+v)
	}
	return b.String()
}

// Compute the catalogue as the union of visible fields. For an actual query
// only union rows of grants covering the WHOLE plan and its requested action.
// A broad read grant cannot donate rows to a narrow export grant.
func (s Spec) authorized(u Actor, id int64, p *Plan, across string, extra ...string) (Spec, RowFilter) {
	out := Spec{Metrics: []Metric{}, Dimensions: []Dimension{}}
	var rows RowFilter
	if u.Access == nil || !u.Active || u.MustChange {
		return out, rows
	}
	action := u.Action
	if action == "" {
		action = "bi:query:execute"
	}
	if !u.Can(action) {
		return out, rows
	}
	userRule, ok := u.Access.Limits.Match(id)
	if !ok {
		return out, rows
	}
	if u.Admin() {
		out = s
	}
	fields := map[string]bool{}
	for _, g := range u.Access.Grants {
		rule, ok := g.Match(id)
		if !ok || !g.Has(action) || !g.Has("bi:query:execute") || (across != "" || len(extra) > 0) && !g.Has("bi:pivot:execute") {
			continue
		}
		filter := g.Rows(u, s)
		if filter.Empty() {
			continue
		}
		granted := map[string]bool{"": true, "day": true}
		for _, m := range s.Metrics {
			if g.Allows(m.Level) && inList(rule.Metrics, m.Key) && inList(userRule.Metrics, m.Key) {
				granted[m.Key] = true
			}
		}
		for _, d := range s.Dimensions {
			if g.Allows(d.Level) && inList(rule.Dimensions, d.Key) && inList(userRule.Dimensions, d.Key) {
				granted[d.Key] = true
			}
		}
		if p != nil {
			if !granted[p.Group] || !granted[p.FilterBy] || !granted[across] ||
				slices.ContainsFunc(extra, func(k string) bool { return !granted[k] }) {
				continue
			}
			valid := true
			for _, k := range p.Metrics {
				if !granted[k] {
					valid = false
					break
				}
			}
			if !valid {
				continue
			}
		}
		rows.Union(filter)
		for k := range granted {
			fields[k] = true
		}
	}
	if !u.Admin() {
		for _, m := range s.Metrics {
			if fields[m.Key] {
				m.Field = ""
				m.Denom = ""
				m.WhereField, m.WhereValue = "", ""
				out.Metrics = append(out.Metrics, m)
			}
		}
		for _, d := range s.Dimensions {
			if fields[d.Key] {
				out.Dimensions = append(out.Dimensions, d)
			}
		}
	}
	if p != nil {
		rows.Fields = append(rows.Fields, p.Metrics...)
		for _, k := range append([]string{p.Group, p.FilterBy, across}, extra...) {
			if k != "" && k != "day" && !slices.Contains(rows.Fields, k) {
				rows.Fields = append(rows.Fields, k)
			}
		}
		slices.Sort(rows.Fields)
	}
	return out, rows
}
func (s Spec) Catalog(u Actor, id int64) Spec {
	out, _ := s.authorized(u, id, nil, "")
	return out
}
func (s Spec) Bind(u Actor, p Plan, across string) (Actor, error) {
	return s.bindFields(u, p, across)
}

// BindGrain requires a single grant covering every field of a linked source.
// Even when linking on day alone, the server uses the protected department
// dimension. Never union partial grants into new combinations of fields.
func (s Spec) BindGrain(u Actor, p Plan, keys []string) (Actor, error) {
	if len(keys) > 6 {
		return u, Denied
	}
	for _, k := range keys {
		if _, ok := s.Dimension(k); !ok {
			return u, Denied
		}
	}
	return s.bindFields(u, p, "day", keys...)
}
func (s Spec) bindFields(u Actor, p Plan, across string, keys ...string) (Actor, error) {
	if p.Source <= 0 {
		return u, Denied
	}
	out, rows := s.authorized(u, p.Source, &p, across, keys...)
	if rows.Empty() || len(rows.Encoded()) > 24000 {
		return u, Denied
	}
	if err := p.Check(out); err != nil {
		return u, err
	}
	if across != "" && across != "day" {
		if _, ok := out.Dimension(across); !ok {
			return u, Denied
		}
	}
	u.Filter = &rows
	return u, nil
}
func (u Actor) DocumentVisible(id, owner int64, dept, level, action string) bool {
	if !u.Can(action) || !inList(u.Access.Limits.Documents, id) {
		return false
	}
	if u.Admin() {
		return true
	}
	for _, g := range u.Access.Grants {
		if !g.Has(action) || !g.Allows(level) || !inList(g.Documents, id) {
			continue
		}
		if g.Scope == "self" {
			if owner == u.ID && (dept == u.Dept || dept == "*") {
				return true
			}
			continue
		}
		if dept == "*" || g.Scope == "all" || g.Scope == "department" && dept == u.Dept || (g.Scope == "tree" || g.Scope == "selected") && slices.Contains(g.Departments, dept) {
			return true
		}
	}
	return false
}
