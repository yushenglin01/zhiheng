package analytics

import (
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"zhiheng/internal/core"
)

// Table contains the exact grouping sets calculated by Rill under ONE
// field/row grant. Only the optional dependent attribute needs a local
// roll-up, because it can have no physical column in another data source.
type Table struct {
	Grain []core.Row
	Total core.Row
	Views map[string][]core.Row
}

type Proof struct {
	From     string  `json:"from"`
	To       string  `json:"to"`
	Full     bool    `json:"full"`
	Matched  int     `json:"matched"`
	Keys     int     `json:"keys"`
	BySource []int   `json:"bySource,omitempty"`
	RawRows  []int64 `json:"rawRows,omitempty"`
	Multi    int     `json:"multi"`
	Direct   int64   `json:"direct"`
	Hidden   bool    `json:"hidden,omitempty"`
}
type Result struct {
	Proof Proof
	Total core.Row
	Views [][]core.Row
}
type grain struct {
	dept   string
	dims   []string
	rows   []core.Row
	counts []int64
}
type bucket struct {
	row      core.Row
	present  []bool
	unpaired [][]bool
	sums     map[string]*big.Rat
}

func newBucket(n int) *bucket {
	t := &bucket{row: core.Row{}, present: make([]bool, n), sums: map[string]*big.Rat{}}
	for range n {
		t.unpaired = append(t.unpaired, make([]bool, n))
	}
	return t
}
func rat(v any) *big.Rat {
	if v == nil {
		return nil
	}
	s := fmt.Sprint(v)
	if len(s) > 80 {
		return nil
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil
	}
	return n
}
func number(v *big.Rat) any {
	if v == nil {
		return nil
	}
	s := strings.TrimRight(strings.TrimRight(v.FloatString(12), "0"), ".")
	if s == "-0" {
		s = "0"
	}
	return json.Number(s)
}
func (b Binding) calculate(t *bucket) {
	for i, f := range b.Formulas {
		x, y := rat(t.row[f.Left]), rat(t.row[f.Right])
		key := Calc(i)
		t.row[key] = nil
		if x == nil || y == nil || t.unpaired[b.Owners[f.Left]][b.Owners[f.Right]] {
			continue
		}
		if f.Op == "difference" {
			t.row[key] = number(x.Sub(x, y))
		} else if y.Sign() != 0 {
			if f.Op == "percent" {
				x.Mul(x, big.NewRat(100, 1))
			}
			t.row[key] = number(x.Quo(x, y))
		}
	}
}

// Single uses the same public chart keys as a linked dashboard, without
// requesting protected join metadata or requiring pivot permissions.
func (b Binding) Single(t Table) (Result, error) {
	out := Result{}
	if len(b.Inputs) != 1 {
		return out, core.Conflict
	}
	copyValues := func(r core.Row) core.Row {
		v := newBucket(1)
		for k, raw := range b.Inputs[0].Raw {
			v.row[k] = r[raw]
		}
		b.calculate(v)
		return v.row
	}
	out.Total = copyValues(t.Total)
	days := map[string]bool{}
	for _, g := range b.Groups {
		dim, j := "day", -1
		for idx, l := range b.Links {
			if g == Key(idx) {
				j = idx
				dim = l.Fields[0]
			}
		}
		seen := map[string]bool{}
		rows := []core.Row{}
		for _, raw := range t.Views[g] {
			value, ok := raw[dim].(string)
			if !ok || value == "" {
				return out, core.Bad("分组字段包含空值，请先处理缺失的分类")
			}
			if j >= 0 {
				value = b.Label(0, j, value)
			} else {
				days[value] = true
			}
			if seen[value] {
				return out, core.Bad("统一编码会合并不同分组，请调整映射")
			}
			seen[value] = true
			row := copyValues(raw)
			row[g] = value
			rows = append(rows, row)
		}
		out.Views = append(out.Views, rows)
	}
	start, _ := time.Parse(time.DateOnly, b.From)
	for i := 0; i < b.Days(); i++ {
		d := start.AddDate(0, 0, i).Format(time.DateOnly)
		if !days[d] {
			return out, core.Fail(409, "当前范围缺少 "+d+" 的记录，请确认数据是否到齐或调整日期")
		}
	}
	return out, nil
}

// A dimension snapshot contributes attributes, never measures. Its key
// may be a subset of the shared fact grain, but always includes department.
func (b Binding) lookupKey(index int, dept string, dims []string) string {
	key := []string{dept}
	for _, j := range b.Shared {
		if b.Links[j].Fields[index] != "" {
			key = append(key, dims[j+1])
		}
	}
	return strings.Join(key, "\x00")
}

type lookup struct {
	dims  []string
	count int64
	row   core.Row
}

func (b Binding) collect(tables []Table, proof *Proof) (map[string]*grain, error) {
	facts := map[string]*grain{}
	n := len(tables)
	lookups := make([]map[string]lookup, n)
	for i, t := range tables {
		static := b.Sources[i].Lookup
		if static {
			lookups[i] = map[string]lookup{}
		}
		proof.BySource = append(proof.BySource, len(t.Grain))
		proof.RawRows = append(proof.RawRows, 0)
		days := map[string]bool{}
		aliases := map[[2]string]string{}
		for _, row := range t.Grain {
			dt, _ := row["business_day"].(string)
			dept, _ := row["scope_dept"].(string)
			count, e := strconv.ParseInt(fmt.Sprint(row["__zh_rows"]), 10, 64)
			if e != nil || count < 1 || count > 150000 || !static && (dt < b.From || dt > b.To) || !strings.HasPrefix(dept, "D") || len(dept) <= 1 {
				return nil, core.EngineDown
			}
			days[dt] = true
			values := make([]string, len(b.Links)+1)
			values[0] = dt
			canonical := []string{dt, dept}
			for j, l := range b.Links {
				if l.Fields[i] == "" {
					continue
				}
				original, ok := row[l.Fields[i]].(string)
				if !ok || !core.Text(original, 256) {
					return nil, core.Bad(fmt.Sprintf("来源 %d 的「%s」有空值或无效键，请修正映射", i+1, l.Name))
				}
				v := b.Label(i, j, original)
				token := [2]string{Key(j), v}
				if prev := aliases[token]; prev != "" && prev != original {
					return nil, core.Bad("编码翻译会合并不同的原始值，请检查「" + l.Name + "」")
				}
				aliases[token] = original
				if !static && b.FilterBy == Key(j) && v != b.FilterValue {
					return nil, core.Bad("筛选值与统一编码不符，请检查映射")
				}
				values[j+1] = v
				if slices.Contains(b.Shared, j) {
					canonical = append(canonical, v)
				}
			}
			proof.RawRows[i] += count
			if static {
				key := b.lookupKey(i, dept, values)
				if _, ok := lookups[i][key]; ok {
					return nil, core.Bad(fmt.Sprintf("维表 %d 在同一部门和业务键下有多个属性值，请补充关联字段或先统一版本", i+1))
				}
				lookups[i][key] = lookup{values, count, row}
				continue
			}
			id := strings.Join(canonical, "\x00")
			a := facts[id]
			if a == nil {
				a = &grain{dept: dept, dims: values, rows: make([]core.Row, n), counts: make([]int64, n)}
				facts[id] = a
			}
			if a.rows[i] != nil {
				return nil, core.Bad(fmt.Sprintf("来源 %d 在同一个关联键下返回多个属性值。请补足关联字段或先统一属性", i+1))
			}
			for j, v := range values {
				if v != "" {
					a.dims[j] = v
				}
			}
			a.rows[i], a.counts[i] = row, count
		}
		if static {
			continue
		}
		start, _ := time.Parse(time.DateOnly, b.From)
		for j := 0; j < b.Days(); j++ {
			d := start.AddDate(0, 0, j).Format(time.DateOnly)
			if !days[d] {
				return nil, core.Fail(409, fmt.Sprintf("来源 %d 缺少 %s 的数据，请核对日期、筛选和快照", i+1, d))
			}
		}
	}
	proof.Keys = len(facts)
	for _, a := range facts {
		for i, table := range lookups {
			if table == nil {
				continue
			}
			entry, ok := table[b.lookupKey(i, a.dept, a.dims)]
			if !ok {
				return nil, core.Fail(409, fmt.Sprintf("维表 %d 缺少对应的部门或业务键，请检查来源和编码映射", i+1))
			}
			for _, j := range b.Attributes {
				if b.Links[j].Fields[i] != "" {
					a.dims[j+1] = entry.dims[j+1]
				}
			}
			a.rows[i], a.counts[i] = entry.row, entry.count
		}
		product := int64(1)
		repeated := 0
		for _, c := range a.counts {
			if c == 0 {
				product = 0
				break
			}
			if c > 1 {
				repeated++
			}
			if product > (1<<63-1)/c {
				return nil, core.Bad("关联键重复次数过大，请细化业务粒度")
			}
			product *= c
		}
		if product == 0 {
			continue
		}
		if product > (1<<63-1)-proof.Direct {
			return nil, core.Bad("直接关联行数超出可核对范围，请增加关联字段")
		}
		proof.Direct += product
		proof.Matched++
		if repeated >= 2 {
			proof.Multi++
		}
	}
	proof.Full = proof.Matched == proof.Keys
	if !proof.Full && (b.Match == "strict" || len(b.Attributes) > 0) {
		return nil, core.Fail(409, "存在未匹配的关联键，请检查日期、部门、编码映射或改为保留全部分组。带出单表属性时必须完整匹配")
	}
	return facts, nil
}

func (t *bucket) add(b Binding, a *grain, aggregate bool) {
	for i, r := range a.rows {
		if r == nil {
			continue
		}
		t.present[i] = true
		for j, other := range a.rows {
			if other == nil {
				t.unpaired[i][j], t.unpaired[j][i] = true, true
			}
		}
		if !aggregate {
			continue
		}
		for _, m := range b.Output {
			raw, ok := b.Inputs[i].Raw[m.Key]
			if !ok {
				continue
			}
			v := rat(r[raw])
			if v == nil {
				continue
			}
			old := t.sums[m.Key]
			switch {
			case old == nil:
				t.sums[m.Key] = v
			case m.Agg == "min":
				if v.Cmp(old) < 0 {
					t.sums[m.Key] = v
				}
			case m.Agg == "max":
				if v.Cmp(old) > 0 {
					t.sums[m.Key] = v
				}
			default:
				old.Add(old, v)
			}
		}
	}
}

func (b Binding) attach(tables []Table, group string, j int, entries map[string]*bucket) error {
	for i, table := range tables {
		if b.Sources[i].Lookup {
			continue
		}
		linked := j >= 0 && slices.Contains(b.Attributes, j)
		if linked {
			// Never roll up non-additive metrics such as averages or distinct
			// counts. Bind excludes them from attribute projections.
			for _, e := range entries {
				for key := range b.Inputs[i].Raw {
					e.row[key] = number(e.sums[key])
				}
			}
			continue
		}
		dim := "day"
		if j >= 0 {
			dim = b.Links[j].Fields[i]
		}
		seen := map[string]bool{}
		for _, r := range table.Views[group] {
			v, ok := r[dim].(string)
			if !ok {
				return core.EngineDown
			}
			if j >= 0 {
				v = b.Label(i, j, v)
			}
			t := entries[v]
			if t == nil || seen[v] || !t.present[i] {
				return core.Conflict
			}
			seen[v] = true
			for key, raw := range b.Inputs[i].Raw {
				val, exists := r[raw]
				if !exists {
					return core.EngineDown
				}
				t.row[key] = val
			}
		}
		for v, t := range entries {
			if t.present[i] != seen[v] {
				return core.Conflict
			}
			if !t.present[i] {
				for key := range b.Inputs[i].Raw {
					t.row[key] = nil
				}
			}
		}
	}
	return nil
}

// Merge never multiplies raw records. The inner-join cardinality is a
// diagnostic only. Even totals and distinct counts come from a dedicated
// Rill grouping set, never by adding already displayed cells.
func (b Binding) Merge(tables []Table, privileged bool) (Result, error) {
	out := Result{Proof: Proof{From: b.From, To: b.To}}
	if len(tables) != len(b.Inputs) || len(tables) < 2 {
		return out, core.Conflict
	}
	facts, e := b.collect(tables, &out.Proof)
	if !privileged {
		out.Proof = Proof{From: b.From, To: b.To, Full: out.Proof.Full, Hidden: true}
	}
	if e != nil {
		return out, e
	}
	total := newBucket(len(tables))
	for _, a := range facts {
		total.add(b, a, len(b.Attributes) > 0)
	}
	for i, t := range tables {
		for key, raw := range b.Inputs[i].Raw {
			v, ok := t.Total[raw]
			if !ok {
				return out, core.EngineDown
			}
			if len(b.Attributes) > 0 {
				overall, sum := rat(v), total.sums[key]
				if (overall == nil) != (sum == nil) || overall != nil && overall.FloatString(8) != sum.FloatString(8) {
					return out, core.Fail(409, "按关联键汇总与来源总计不一致，请检查空值或指标粒度")
				}
			}
			total.row[key] = v
		}
	}
	b.calculate(total)
	out.Total = total.row
	for _, group := range b.Groups {
		j := -1
		for k := range b.Links {
			if group == Key(k) {
				j = k
			}
		}
		entries := map[string]*bucket{}
		linked := slices.Contains(b.Attributes, j)
		for _, a := range facts {
			v := a.dims[j+1]
			if v == "" {
				return out, core.Bad("缺少关联属性")
			}
			if entries[v] == nil {
				entries[v] = newBucket(len(tables))
				entries[v].row[group] = v
			}
			entries[v].add(b, a, linked)
		}
		if len(entries) > 500 {
			return out, core.Bad("单个视图超过 500 组，请缩小统计范围或隐藏高基数关联列")
		}
		if err := b.attach(tables, group, j, entries); err != nil {
			return out, err
		}
		rows := make([]core.Row, 0, len(entries))
		for _, t := range entries {
			b.calculate(t)
			rows = append(rows, t.row)
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i][group].(string) < rows[j][group].(string) })
		out.Views = append(out.Views, rows)
	}
	return out, nil
}
