package analytics

import (
	"math/big"
	"slices"
	"sort"
	"zhiheng/internal/core"
)

// Each dimension is an independent view of the same change. Contributions
// from different dimensions must not be added to one another.
type Breakdown struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	Mode       string   `json:"mode"` // additive, rate or compare
	Reason     string   `json:"reason,omitempty"`
	Count      int      `json:"count"`
	Rows       []Driver `json:"rows"`
	Mix        any      `json:"mix"`
	Within     any      `json:"within"`
	WeightName string   `json:"weightName,omitempty"`
	WeightUnit string   `json:"weightUnit,omitempty"`
	Fixed      any      `json:"fixed,omitempty"`
}
type Driver struct {
	Label          string `json:"label"`
	Presence       string `json:"presence"`
	Current        any    `json:"current"`
	Previous       any    `json:"previous"`
	Delta          any    `json:"delta"`
	Effect         any    `json:"effect"`
	CurrentWeight  any    `json:"currentWeight"`
	PreviousWeight any    `json:"previousWeight"`
	CurrentBase    any    `json:"currentBase,omitempty"`
	PreviousBase   any    `json:"previousBase,omitempty"`
	Mix            any    `json:"mix"`
	Within         any    `json:"within"`
}

func diff(x, y *big.Rat) *big.Rat {
	if x == nil || y == nil {
		return nil
	}
	return new(big.Rat).Sub(x, y)
}
func add(x, y *big.Rat) *big.Rat { return new(big.Rat).Add(x, y) }
func magnitude(x *big.Rat) *big.Rat {
	if x == nil {
		return new(big.Rat)
	}
	return new(big.Rat).Abs(x)
}
func matching(x, y *big.Rat) bool {
	// Permit rounding of public ratio values to 12 decimal places, never
	// approximate an unreconciled total by scaling the visible groups.
	return x != nil && y != nil && magnitude(diff(x, y)).Cmp(big.NewRat(1, 1_000_000_000)) <= 0
}

// Confirms that a second, filtered execution matches the original group
// before presenting any other dimension of that group.
func (r Driver) Matches(m Movement) bool {
	return r.Presence == "both" && matching(rat(r.Current), rat(m.Current)) && matching(rat(r.Previous), rat(m.Previous))
}
func additive(m core.Metric) bool {
	return slices.Contains([]string{"sum", "difference", "count"}, m.Agg)
}

// WithReleasedRates recognizes a native published ratio when both operands
// are also selected, authorized SUM measures from the same publication.
// Identical names, similar values or inferred weights are never sufficient.
func (p Plan) WithReleasedRates(specs []core.Spec) Plan {
	p.releasedRates = nil
	for j, spec := range specs {
		for _, r := range spec.Metrics {
			if r.Agg != "ratio" || r.Field == "" || r.Denom == "" || !slices.Contains(p.Metrics, Measure(j, r.Key)) {
				continue
			}
			for _, left := range spec.Metrics {
				if left.Agg != "sum" || left.Field != r.Field || left.WhereField != r.WhereField || left.WhereValue != r.WhereValue || !slices.Contains(p.Metrics, Measure(j, left.Key)) {
					continue
				}
				for _, right := range spec.Metrics {
					if right.Agg != "sum" || right.Field != r.Denom || right.WhereField != r.WhereField || right.WhereValue != r.WhereValue || !slices.Contains(p.Metrics, Measure(j, right.Key)) || max(right.Divisor, 1) != max(left.Divisor, 1) {
						continue
					}
					if p.releasedRates == nil {
						p.releasedRates = map[string]Formula{}
					}
					op := "quotient"
					if r.Unit == "%" {
						op = "percent"
					}
					p.releasedRates[Measure(j, r.Key)] = Formula{Op: op, Left: Measure(j, left.Key), Right: Measure(j, right.Key)}
				}
			}
		}
	}
	return p
}

func splitPossible(plan Plan, metrics []core.Metric, main core.Metric) (string, Formula, string) {
	if f, ok := plan.releasedRates[main.Key]; ok && main.Agg == "ratio" {
		spec := core.Spec{Metrics: metrics}
		_, hasLeft := spec.Metric(f.Left)
		r, hasRight := spec.Metric(f.Right)
		if hasLeft && hasRight {
			return "rate", f, r.Name
		}
	}
	for i, f := range plan.Formulas {
		if Calc(i) != main.Key {
			continue
		}
		spec := core.Spec{Metrics: metrics}
		a, ok := spec.Metric(f.Left)
		b, ok2 := spec.Metric(f.Right)
		if !ok || !ok2 || !additive(a) || !additive(b) {
			return "compare", f, ""
		}
		if f.Op == "percent" || f.Op == "quotient" {
			return "rate", f, b.Name
		}
		if f.Op == "difference" {
			return "additive", f, ""
		}
	}
	if additive(main) {
		return "additive", Formula{}, ""
	}
	return "compare", Formula{}, ""
}

func groupIndex(v core.Result) (map[string]core.Row, bool) {
	rows := map[string]core.Row{}
	for _, r := range v.Rows {
		name, ok := r[v.Plan.Group].(string)
		if !ok || name == "" || rows[name] != nil {
			return nil, false
		}
		rows[name] = r
	}
	return rows, !v.Limited && len(rows) > 0
}
func reconciles(rows map[string]core.Row, total core.Row, k string) bool {
	sum := new(big.Rat)
	for _, r := range rows {
		n := rat(r[k])
		if n == nil {
			return false
		}
		sum.Add(sum, n)
	}
	return matching(sum, rat(total[k]))
}

// A period rate is the denominator-weighted mean of its group rates.
// Do not infer weights from the rates themselves, or use negative weights.
func rateParts(r core.Row, total *big.Rat, key string, f Formula) (*big.Rat, *big.Rat, bool) {
	if total == nil || total.Sign() <= 0 {
		return nil, nil, false
	}
	if r == nil {
		return new(big.Rat), nil, true
	}
	n, d := rat(r[f.Left]), rat(r[f.Right])
	if n == nil || d == nil || d.Sign() <= 0 {
		return nil, nil, false
	}
	if f.Op == "percent" {
		n.Mul(n, big.NewRat(100, 1))
	}
	rate := n.Quo(n, d)
	return new(big.Rat).Quo(d, total), rate, matching(rate, rat(r[key]))
}
func breakdown(p Plan, m core.Metric, dim core.Dimension, now, before core.Result) Breakdown {
	b := Breakdown{Key: dim.Key, Name: dim.Name, Mode: "compare", Rows: []Driver{}}
	c, ok := groupIndex(now)
	v, ok2 := groupIndex(before)
	if !ok || !ok2 || now.Plan.Group != before.Plan.Group {
		b.Reason = "分组缺失、重复或不完整，无法分解"
		return b
	}
	keys := make([]string, 0, len(c)+len(v))
	for name := range c {
		keys = append(keys, name)
	}
	for name := range v {
		if c[name] == nil {
			keys = append(keys, name)
		}
	}
	b.Count = len(keys)
	mode, f, w := splitPossible(p, now.Metrics, m)
	valid := mode != "compare"
	if mode == "additive" {
		valid = reconciles(c, now.Total, m.Key) && reconciles(v, before.Total, m.Key)
	} else if mode == "rate" {
		for _, k := range []string{f.Left, f.Right} {
			valid = valid && reconciles(c, now.Total, k) && reconciles(v, before.Total, k)
		}
	}
	mix, within, net := new(big.Rat), new(big.Rat), new(big.Rat)
	fixed, sameGroups := new(big.Rat), true
	for _, key := range keys {
		a, z := c[key], v[key]
		x, y := rat(a[m.Key]), rat(z[m.Key])
		r := Driver{Label: key, Current: number(x), Previous: number(y), Delta: number(diff(x, y)), Presence: "both"}
		if a == nil {
			r.Presence = "lost"
		} else if z == nil {
			r.Presence = "new"
		}
		if mode == "additive" && valid {
			// An absent group has no contribution, distinct from an existing
			// group with an unknown value, which fails reconciliation above.
			if a == nil {
				x = new(big.Rat)
			}
			if z == nil {
				y = new(big.Rat)
			}
			d := diff(x, y)
			r.Effect = number(d)
			net.Add(net, d)
		} else if mode == "rate" && valid {
			w1, r1, good := rateParts(a, rat(now.Total[f.Right]), m.Key, f)
			w0, r0, prior := rateParts(z, rat(before.Total[f.Right]), m.Key, f)
			valid = good && prior
			if valid {
				// A fixed-weight comparison uses observed rates only. It is
				// separate from the symmetric change decomposition below.
				if r1 != nil && r0 != nil {
					fixed.Add(fixed, rat(number(new(big.Rat).Mul(w0, r1))))
				} else {
					sameGroups = false
				}
				r.CurrentBase, r.PreviousBase = number(rat(a[f.Right])), number(rat(z[f.Right]))
				// For entry or exit assign the entire change to mix. No within-group
				// improvement can be inferred from a single period.
				if r1 == nil {
					r1 = r0
				}
				if r0 == nil {
					r0 = r1
				}
				half := big.NewRat(1, 2)
				dm := diff(w1, w0)
				dm.Mul(dm, add(r1, r0)).Mul(dm, half)
				dr := diff(r1, r0)
				dr.Mul(dr, add(w1, w0)).Mul(dr, half)
				r.CurrentWeight = number(w1.Mul(w1, big.NewRat(100, 1)))
				r.PreviousWeight = number(w0.Mul(w0, big.NewRat(100, 1)))
				r.Mix, r.Within, r.Effect = number(dm), number(dr), number(add(dm, dr))
				// Bound the sum of unrelated denominators for high-cardinality views.
				mix.Add(mix, rat(r.Mix))
				within.Add(within, rat(r.Within))
				net.Add(net, rat(r.Effect))
			}
		}
		b.Rows = append(b.Rows, r)
	}
	if valid && matching(net, diff(rat(now.Total[m.Key]), rat(before.Total[m.Key]))) {
		b.Mode = mode
		if mode == "rate" {
			b.Mix, b.Within, b.WeightName = number(mix), number(within), w
			base, _ := (core.Spec{Metrics: now.Metrics}).Metric(f.Right)
			b.WeightUnit = base.Unit
			if sameGroups {
				b.Fixed = number(fixed)
			}
		}
	} else {
		b.Reason = "指标不可加总或缺少可核对的分母，仅展示组内变化"
		if mode != "compare" {
			b.Reason = "分母非正、分组缺值或合计无法对齐，仅展示组内变化"
		}
		for i := range b.Rows {
			r := &b.Rows[i]
			r.Effect, r.Mix, r.Within, r.CurrentWeight, r.PreviousWeight = nil, nil, nil, nil, nil
			r.CurrentBase, r.PreviousBase = nil, nil
		}
	}
	score := func(r Driver) *big.Rat {
		if b.Mode == "compare" {
			return magnitude(rat(r.Delta))
		}
		return magnitude(rat(r.Effect))
	}
	sort.Slice(b.Rows, func(i, j int) bool {
		a, z := b.Rows[i], b.Rows[j]
		if cmp := score(a).Cmp(score(z)); cmp != 0 {
			return cmp > 0
		}
		return a.Label < z.Label
	})
	if len(b.Rows) > 8 {
		if b.Mode != "compare" {
			rest, otherMix, otherWithin := new(big.Rat), new(big.Rat), new(big.Rat)
			for _, r := range b.Rows[8:] {
				rest.Add(rest, rat(r.Effect))
				if b.Mode == "rate" {
					otherMix.Add(otherMix, rat(r.Mix))
					otherWithin.Add(otherWithin, rat(r.Within))
				}
			}
			other := Driver{Presence: "rest", Label: "其他分组合计", Effect: number(rest)}
			if b.Mode == "rate" {
				other.Mix, other.Within = number(otherMix), number(otherWithin)
			}
			b.Rows = append(b.Rows[:8], other)
		} else {
			b.Rows = b.Rows[:8]
		}
	}
	return b
}
