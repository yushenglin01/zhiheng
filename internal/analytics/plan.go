// Package analytics binds a reusable dashboard to released, authorized metrics.
// It never receives credentials, raw tables or SQL.
package analytics

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/core"
)

type Ref struct {
	ID      int64 `json:"id"`
	Version int64 `json:"version"`
	// Only a person can opt into an undated, snapshot-wide lookup.
	Lookup bool `json:"lookup,omitempty"`
}
type Source struct {
	Ref
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	From      string            `json:"from"`
	To        string            `json:"to"`
	AsOf      time.Time         `json:"asOf"`
	Spec      core.Spec         `json:"-"`
	Fields    map[string]string `json:"fields,omitempty"`
	WarnHours int               `json:"-"`
	StopHours int               `json:"-"`
}
type Rename struct {
	Source int    `json:"source"` // one based within this definition
	From   string `json:"from"`
	To     string `json:"to"`
}

// A shared key has one dimension per source. An attribute has just one
// dimension and MUST be functionally determined by the shared keys.
type Link struct {
	Name   string   `json:"name"`
	Fields []string `json:"fields"`
	Labels []Rename `json:"labels,omitempty"`
	Hidden bool     `json:"hidden,omitempty"`
}
type Formula struct {
	Name  string `json:"name"`
	Op    string `json:"op"`
	Left  string `json:"left"`
	Right string `json:"right"`
}
type Chart struct {
	Group  string `json:"group"`
	Metric string `json:"metric"`
	Kind   string `json:"kind"`
}
type Design struct {
	Title       string    `json:"title"`
	From        string    `json:"from"`
	To          string    `json:"to"`
	Compare     bool      `json:"compare"`
	Metrics     []string  `json:"metrics"`
	Links       []Link    `json:"links"`
	Formulas    []Formula `json:"formulas"`
	FilterBy    string    `json:"filterBy"`
	FilterValue string    `json:"filterValue"`
	Charts      []Chart   `json:"charts"`
}
type Plan struct {
	Design
	Sources []Ref  `json:"sources"`
	Match   string `json:"match"`
	DayOnly bool   `json:"dayOnly,omitempty"`
	// Populated from trusted release metadata, never from request JSON.
	releasedRates map[string]Formula
}

func Key(i int) string                     { return fmt.Sprintf("k%d", i+1) }
func Calc(i int) string                    { return fmt.Sprintf("calc%d", i+1) }
func Measure(index int, key string) string { return fmt.Sprintf("s%d_%s", index+1, key) }

type Input struct {
	Query      core.Plan
	Fields     []string
	Raw        map[string]string // unique dashboard key -> released metric key
	CheckAlias bool
}
type Binding struct {
	Plan
	Inputs     []Input
	Dimensions []core.Dimension
	Output     []core.Metric
	Groups     []string
	Owners     map[string]int
	Shared     []int
	Attributes []int
	names      []map[string]string
}

func (p Plan) Window(days int) Plan {
	if days <= 0 {
		return p
	}
	a, _ := time.Parse(time.DateOnly, p.From)
	b, _ := time.Parse(time.DateOnly, p.To)
	p.From = a.AddDate(0, 0, -days).Format(time.DateOnly)
	p.To = b.AddDate(0, 0, -days).Format(time.DateOnly)
	return p
}
func (p Plan) Days() int {
	a, _ := time.Parse(time.DateOnly, p.From)
	b, _ := time.Parse(time.DateOnly, p.To)
	return int(b.Sub(a)/(24*time.Hour)) + 1
}
func CommonRange(src []Source) (string, string) {
	start, end := "", "9999-12-31"
	for _, s := range src {
		if s.Lookup {
			continue
		}
		start = max(start, s.From)
		end = min(end, s.To)
	}
	return start, end
}

// Identical display names remain independent choices. A matching name is
// neither proof of identity nor permission to add the amounts together.
func Catalog(src []Source) core.Spec {
	counts := map[string]int{}
	for _, s := range src {
		if s.Lookup {
			continue
		}
		for _, m := range s.Spec.Metrics {
			counts[strings.ToLower(m.Name)]++
		}
	}
	var spec core.Spec
	for i, s := range src {
		if s.Lookup {
			continue
		}
		for _, m := range s.Spec.Metrics {
			m.Key = Measure(i, m.Key)
			m.Field, m.Denom, m.WhereField, m.WhereValue = "", "", "", ""
			if counts[strings.ToLower(m.Name)] > 1 {
				m.Aliases = strings.Trim(m.Name+","+m.Aliases, ",")
				m.Name = fmt.Sprintf("%s · %s", s.Name, m.Name)
			}
			spec.Metrics = append(spec.Metrics, m)
		}
	}
	return spec
}

func Bind(p Plan, src []Source) (Binding, error) {
	b := Binding{Plan: p, Inputs: make([]Input, len(src)), Groups: []string{"day"}, Owners: map[string]int{}, Dimensions: []core.Dimension{}}
	if !core.Text(p.Title, 60) || len(src) < 1 || len(src) > 4 || len(p.Sources) != len(src) || p.Match != "strict" && p.Match != "full" {
		return b, core.Bad("请确认看板名称、1 到 4 个数据源和关联方式")
	}
	if len(p.Metrics) < 1 || len(p.Formulas) > 4 || len(p.Metrics)+len(p.Formulas) > 8 {
		return b, core.Bad("至少一个基础指标，计算指标最多 4 个，两者合计最多 8 个")
	}
	if len(p.Links) > 6 {
		return b, core.Bad("最多 6 个关联或属性字段")
	}
	if len(p.Charts) > 8 {
		return b, core.Bad("看板最多 8 张图，可在图中切换指标")
	}
	known := map[string]bool{"day": true, "日期": true, "部门": true}
	facts := 0
	for i, s := range src {
		if s.ID < 1 || s.Version < 1 || s.Ref != p.Sources[i] || slices.ContainsFunc(src[:i], func(o Source) bool { return s.ID == o.ID }) {
			return b, core.Conflict
		}
		b.Inputs[i] = Input{Query: core.Plan{Source: s.ID, From: p.From, To: p.To}, Raw: map[string]string{}}
		if !s.Lookup {
			facts++
		}
	}
	if facts < 1 || len(src)-facts > 2 {
		return b, core.Bad("至少一张业务表，快照维表最多两张")
	}
	for j, l := range p.Links {
		if !core.Text(l.Name, 40) || known[strings.ToLower(l.Name)] || len(l.Fields) != len(src) || len(l.Labels) > 100 {
			return b, core.Bad("请检查关联名称、字段数量和编码映射，每列最多 100 个映射")
		}
		known[strings.ToLower(l.Name)] = true
		count, factCount, owner := 0, 0, -1
		for i, key := range l.Fields {
			if key == "" {
				continue
			}
			if _, ok := src[i].Spec.Dimension(key); !ok {
				return b, core.Denied
			}
			if slices.Contains(b.Inputs[i].Fields, key) {
				return b, core.Bad("同一个表字段不能重复关联")
			}
			b.Inputs[i].Fields = append(b.Inputs[i].Fields, key)
			count++
			if !src[i].Lookup {
				factCount++
			}
			owner = i
		}
		switch {
		case factCount == facts:
			b.Shared = append(b.Shared, j)
		case count == 1 && !l.Hidden:
			b.Attributes = append(b.Attributes, j)
			b.Owners[Key(j)] = owner
		default:
			return b, core.Bad("公共字段需在每张业务表指定，展示属性只能来自一张表")
		}
		if !l.Hidden {
			b.Groups = append(b.Groups, Key(j))
		}
		b.Dimensions = append(b.Dimensions, core.Dimension{Key: Key(j), Name: l.Name})
		forward, reverse := map[string]string{}, map[string]string{}
		for _, m := range l.Labels {
			if m.Source < 1 || m.Source > len(src) || l.Fields[m.Source-1] == "" || !core.Text(m.From, 120) || !core.Text(m.To, 120) || m.From == m.To {
				return b, core.Bad("编码映射需要有效来源、原值和不同的统一值")
			}
			x, y := labelKey(m.Source-1, m.From), labelKey(m.Source-1, m.To)
			if forward[x] != "" || reverse[y] != "" {
				return b, core.Bad("同一列的编码映射必须一一对应")
			}
			forward[x], reverse[y] = m.To, m.From
		}
		b.names = append(b.names, forward)
		if p.FilterBy == Key(j) {
			if factCount != facts || !core.Text(p.FilterValue, 120) {
				return b, core.Bad("只能使用公共关联字段精确筛选")
			}
			for i := range src {
				// Check the whole lookup under the caller's row scope, including
				// duplicates the fact filter might otherwise hide.
				if src[i].Lookup {
					continue
				}
				value := p.FilterValue
				if v := reverse[labelKey(i, value)]; v != "" {
					b.Inputs[i].CheckAlias = forward[labelKey(i, value)] == ""
					value = v
				} else if forward[labelKey(i, value)] != "" {
					return b, core.Bad("请使用映射后的统一值筛选")
				}
				b.Inputs[i].Query.FilterBy = l.Fields[i]
				b.Inputs[i].Query.FilterValue = value
			}
		}
	}
	if len(b.Groups) > 4 || len(b.Attributes) > 2 {
		return b, core.Bad("除每日趋势外最多展示 3 个维度，其中最多 2 个单表属性")
	}
	if len(src) > 1 && len(b.Shared) == 0 && !p.DayOnly {
		return b, core.Bad("请指定共同维度，或明确确认仅按日期和部门关联")
	}
	if p.DayOnly && len(b.Shared) > 0 {
		return b, core.Bad("按日期和部门关联时请取消额外的公共字段")
	}
	if (p.FilterBy == "") != (p.FilterValue == "") || p.FilterBy != "" && !slices.ContainsFunc(b.Inputs, func(in Input) bool { return in.Query.FilterBy != "" }) {
		return b, core.Bad("请确认筛选列和统一后的值")
	}
	catalog := Catalog(src)
	selected := map[string]core.Metric{}
	for _, key := range p.Metrics {
		m, ok := catalog.Metric(key)
		if !ok {
			return b, core.Denied
		}
		if _, dup := selected[key]; dup {
			return b, core.Bad("指标重复")
		}
		for i, s := range src {
			raw, found := strings.CutPrefix(key, Measure(i, ""))
			if !found {
				continue
			}
			if _, ok = s.Spec.Metric(raw); !ok {
				return b, core.Denied
			}
			b.Inputs[i].Query.Metrics = append(b.Inputs[i].Query.Metrics, raw)
			b.Inputs[i].Raw[key] = raw
			b.Owners[key] = i
			m.Note = s.Name + " · " + m.Name + note(m.Note)
			break
		}
		selected[key] = m
		b.Output = append(b.Output, m)
		known[strings.ToLower(m.Name)] = true
	}
	for i, in := range b.Inputs {
		if src[i].Lookup {
			key := slices.ContainsFunc(b.Shared, func(j int) bool { return p.Links[j].Fields[i] != "" })
			attr := slices.ContainsFunc(b.Attributes, func(j int) bool { return p.Links[j].Fields[i] != "" })
			if !key || !attr || p.Match != "strict" {
				return b, core.Bad("快照维表需至少一个业务键和一个展示属性，并完整匹配")
			}
			if len(src[i].Spec.Metrics) == 0 {
				return b, core.Denied
			}
			// BindGrain requires a grant covering both the dimensions and a
			// visible measure. The lookup query never requests that measure.
			b.Inputs[i].Query.Metrics = []string{src[i].Spec.Metrics[0].Key}
			continue
		}
		if len(in.Query.Metrics) == 0 {
			return b, core.Bad(fmt.Sprintf("请为「%s」选择至少一个授权指标", src[i].Name))
		}
		if e := in.Query.Check(src[i].Spec); e != nil {
			return b, e
		}
		if len(src) > 1 && len(b.Attributes) > 0 {
			for _, k := range in.Query.Metrics {
				m, _ := src[i].Spec.Metric(k)
				if !slices.Contains([]string{"sum", "count", "difference", "min", "max"}, m.Agg) {
					return b, core.Bad("按单表属性拆分时，请选择求和、行数、差额、最小或最大值，再基于合计计算比率")
				}
			}
		}
	}
	for j, f := range p.Formulas {
		l, ok := selected[f.Left]
		r, ok2 := selected[f.Right]
		if !ok || !ok2 || f.Left == f.Right || !core.Text(f.Name, 40) || known[strings.ToLower(f.Name)] {
			return b, core.Bad("计算指标需有不重复的名称和两个不同的已选基础指标")
		}
		known[strings.ToLower(f.Name)] = true
		m := core.Metric{Key: Calc(j), Name: f.Name, Agg: f.Op}
		switch f.Op {
		case "difference":
			if l.Unit != r.Unit {
				return b, core.Bad("差额只能使用单位相同的两个指标")
			}
			m.Unit = l.Unit
			m.Note = l.Name + " − " + r.Name
		case "percent", "quotient":
			if f.Op == "percent" && l.Unit != r.Unit {
				return b, core.Bad("百分比要求分子和分母的单位一致，请先统一币种或单位")
			}
			m.Agg = "ratio"
			m.Note = l.Name + " ÷ " + r.Name
			if f.Op == "percent" {
				m.Unit = "%"
				m.Note += " × 100%"
			} else if l.Unit != r.Unit {
				m.Unit = l.Unit + "/" + r.Unit
			}
		default:
			return b, core.Bad("仅支持差额、百分比或相除，不直接相加可能重叠的来源")
		}
		b.Output = append(b.Output, m)
	}
	seen := map[string]bool{}
	for _, c := range p.Charts {
		identity := c.Group + "|" + c.Metric
		if seen[identity] || !slices.Contains(b.Groups, c.Group) || !slices.ContainsFunc(b.Output, func(m core.Metric) bool { return m.Key == c.Metric }) ||
			!slices.Contains([]string{"auto", "line", "bar", "donut", "table"}, c.Kind) || c.Kind == "line" && c.Group != "day" || c.Kind == "donut" && c.Group == "day" {
			return b, core.Bad("请核对图表类型、分组和指标，同一分组与指标组合只能设置一次")
		}
		seen[identity] = true
	}
	tileCount := len(p.Charts)
	for _, g := range b.Groups {
		if !slices.ContainsFunc(p.Charts, func(c Chart) bool { return c.Group == g }) {
			tileCount++
		}
	}
	if tileCount > 8 {
		return b, core.Bad("含每日趋势和每个展示维度，看板最多 8 张图")
	}
	return b, nil
}
func note(v string) string {
	if v == "" {
		return ""
	}
	return " · " + v
}
func labelKey(i int, v string) string { return fmt.Sprintf("%d:%s", i, v) }
func (b Binding) Label(i, j int, v string) string {
	if label := b.names[j][labelKey(i, v)]; label != "" {
		return label
	}
	return v
}
