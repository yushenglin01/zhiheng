package analytics

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"zhiheng/internal/core"
)

type Policy struct {
	Metric    string   `json:"metric"`
	Direction string   `json:"direction"`
	Limit     float64  `json:"limit"`
	Target    *float64 `json:"target,omitempty"`
	Horizon   int      `json:"horizon"`
	Outlier   bool     `json:"outlier"`
}

func (p Policy) Validate(metrics []core.Metric) (core.Metric, error) {
	m, ok := (core.Spec{Metrics: metrics}).Metric(p.Metric)
	if !ok {
		return m, core.Bad("请选择当前看板中可查看的指标")
	}
	if p.Direction != "down" && p.Direction != "up" || !finite(p.Limit) || p.Limit < 0.01 || p.Limit > 1e6 || p.Horizon < 1 || p.Horizon > 7 ||
		p.Target != nil && (!finite(*p.Target) || math.Abs(*p.Target) > 1e15) {
		return m, core.Bad("请检查预警方向、变化幅度、日目标和 1 到 7 天的预测期")
	}
	return m, nil
}

type Movement struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Current  any    `json:"current"`
	Previous any    `json:"previous"`
	Delta    any    `json:"delta"`
	Change   any    `json:"change"` // percentage points for percent, relative to |prior| otherwise
}
type Fact struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
type Insight struct {
	From      string      `json:"from"`
	To        string      `json:"to"`
	PriorFrom string      `json:"priorFrom,omitempty"`
	PriorTo   string      `json:"priorTo,omitempty"`
	Scope     string      `json:"scope"`
	Policy    Policy      `json:"policy"`
	Status    string      `json:"status"`
	Main      Movement    `json:"main"`
	Metrics   []Movement  `json:"metrics"`
	Drivers   []Breakdown `json:"drivers"`
	Outlook   Outlook     `json:"outlook"`
	Signals   []Fact      `json:"signals"`
	Evidence  []Fact      `json:"evidence"`
	Notes     []string    `json:"notes"`
}

func (i Insight) Triggered() bool { return i.Status == "alert" || i.Status == "watch" }

// Digest selects one independently reconciled breakdown. It never adds
// contributions across dimensions, or attributes causality to a group.
func (i Insight) Digest() []Fact {
	lines := []Fact{}
	appendFact := func(key string) {
		for _, f := range i.Evidence {
			if f.ID == key {
				lines = append(lines, f)
				return
			}
		}
	}
	appendFact("total")
	best := new(big.Rat)
	key := ""
	for _, b := range i.Drivers {
		if b.Mode == "rate" {
			mix, within := magnitude(rat(b.Mix)), magnitude(rat(b.Within))
			if score := add(mix, within); score.Cmp(best) > 0 {
				key, best = b.Key+"-mix", score
			}
		} else if b.Mode == "additive" && len(b.Rows) > 0 {
			if score := magnitude(rat(b.Rows[0].Effect)); score.Cmp(best) > 0 {
				key, best = b.Key+"-1", score
			}
		}
	}
	if key != "" {
		appendFact(key)
	}
	if len(i.Signals) > 0 {
		appendFact(i.Signals[0].ID)
	}
	if i.Status == "normal" {
		appendFact("outlook")
	}
	return lines
}

func movement(m core.Metric, x, y *big.Rat) Movement {
	d := diff(x, y)
	v := Movement{Key: m.Key, Name: m.Name, Unit: m.Unit, Current: number(x), Previous: number(y), Delta: number(d)}
	if d != nil {
		if m.Unit == "%" {
			v.Change = v.Delta
		} else if y.Sign() != 0 {
			v.Change = number(d.Mul(d, big.NewRat(100, 1)).Quo(d, magnitude(y)))
		}
	}
	return v
}
func short(n any, unit string) string {
	r := rat(n)
	if r == nil {
		return "无有效值"
	}
	val := strings.TrimRight(strings.TrimRight(r.FloatString(4), "0"), ".")
	if (val == "0" || val == "-0") && r.Sign() != 0 {
		return fmt.Sprint(number(r)) + unit
	}
	return val + unit
}
func (m Movement) changeUnit() string {
	if m.Unit == "%" {
		return "个百分点"
	}
	return "%"
}
func (m Movement) deltaUnit() string {
	if m.Unit == "%" {
		return "个百分点"
	}
	return m.Unit
}
func (i *Insight) fact(id, s string) { i.Evidence = append(i.Evidence, Fact{id, s}) }
func (i *Insight) flag(id, s string) { i.Signals = append(i.Signals, Fact{id, s}); i.fact(id, s) }
func (i *Insight) driverFacts(b Breakdown) {
	unit := i.Main.deltaUnit()
	if b.Mode == "rate" {
		i.fact(b.Key+"-mix", fmt.Sprintf("按%s拆分，%s占比变化影响 %s，组内表现变化影响 %s", b.Name, b.WeightName, short(b.Mix, unit), short(b.Within, unit)))
	}
	for j, r := range b.Rows[:min(3, len(b.Rows))] {
		s := fmt.Sprintf("%s「%s」前期 %s，本期 %s", b.Name, r.Label, short(r.Previous, i.Main.Unit), short(r.Current, i.Main.Unit))
		if r.Presence == "lost" {
			s += "，本期未出现"
		}
		if r.Presence == "new" {
			s += "，前期未出现"
		}
		if b.Mode == "rate" {
			s += fmt.Sprintf("，%s占比从 %s 到 %s", b.WeightName, short(r.PreviousWeight, "%"), short(r.CurrentWeight, "%"))
		}
		if b.Mode != "compare" {
			s += "，对整体变化贡献 " + short(r.Effect, unit)
		}
		i.fact(fmt.Sprintf("%s-%d", b.Key, j+1), s)
	}
}

// Compare the published decimal values before subtracting. In binary
// floating point, 10.1-10 is slightly less than the inclusive 0.1 limit.
func dailyDeviation(prior []float64, last, median float64, limit *big.Rat, percent bool) bool {
	base := rat(median)
	delta := magnitude(diff(rat(last), base))
	floor := limit
	if !percent {
		floor = new(big.Rat).Mul(magnitude(base), limit)
		floor.Quo(floor, big.NewRat(100, 1))
	}
	if delta.Cmp(floor) < 0 {
		return false
	}
	deviations := make([]*big.Rat, len(prior))
	for j, value := range prior {
		deviations[j] = magnitude(diff(rat(value), base))
	}
	slices.SortFunc(deviations, (*big.Rat).Cmp)
	mad := deviations[len(deviations)/2] // seven prior observations
	return delta.Cmp(new(big.Rat).Mul(mad, big.NewRat(3*14826, 10000))) > 0
}

func (i *Insight) detect() {
	m, p := i.Main, i.Policy
	change := rat(m.Change)
	limit := rat(strconv.FormatFloat(p.Limit, 'f', -1, 64))
	direction, relative := "下降", "低于"
	if p.Direction == "up" {
		direction, relative = "上升", "高于"
	}
	if change == nil {
		i.Notes = append(i.Notes, "缺少等长前期、前期基数为零或指标无有效值，未判断周期变化")
	} else if p.Direction == "down" && change.Cmp(new(big.Rat).Neg(limit)) <= 0 || p.Direction == "up" && change.Cmp(limit) >= 0 {
		i.flag("period", fmt.Sprintf("周期%s %s，达到 %s 的预警线", direction, short(number(magnitude(change)), m.changeUnit()), short(p.Limit, m.changeUnit())))
	}
	hist := i.Outlook.History
	if len(hist) == 0 && (p.Target != nil || p.Outlier) {
		i.Notes = append(i.Notes, "期末日值无效，未判断当日表现")
	}
	if p.Target != nil && len(hist) > 0 {
		last := hist[len(hist)-1]
		if beyond(last.Value, *p.Target, p.Direction) {
			i.flag("actual", fmt.Sprintf("%s 实际 %s，%s日目标 %s", last.Day, short(last.Value, m.Unit), relative, short(*p.Target, m.Unit)))
		}
	}
	if p.Outlier {
		if len(hist) < 8 {
			i.Notes = append(i.Notes, "日异常检测需要期末和此前连续 7 天的有效值")
		} else {
			prior := make([]float64, 7)
			for j, r := range hist[len(hist)-8 : len(hist)-1] {
				prior[j] = r.Value
			}
			med := median(prior)
			last := hist[len(hist)-1]
			if m.Unit != "%" && med == 0 {
				i.Notes = append(i.Notes, "此前 7 天中位数为零，未按相对幅度判断日异常")
			} else if beyond(last.Value, med, p.Direction) && dailyDeviation(prior, last.Value, med, limit, m.Unit == "%") {
				i.flag("outlier", fmt.Sprintf("%s 日值 %s，明显%s此前 7 天中位数 %s", last.Day, short(last.Value, m.Unit), relative, short(med, m.Unit)))
			}
		}
	}
	if len(i.Signals) > 0 {
		i.Status = "alert"
	} else if len(i.Notes) > 0 {
		i.Status = "insufficient"
	} else {
		i.Status = "normal"
	}
	if len(i.Outlook.Future) > 0 {
		f := i.Outlook.Future[0]
		i.fact("outlook", fmt.Sprintf("%s 预估 %s，历史误差带 %s 至 %s，回测 %d 次，不是实际结果", f.Day, short(f.Value, m.Unit), short(f.Low, m.Unit), short(f.High, m.Unit), f.Tests))
	}
	if p.Target != nil {
		if len(i.Outlook.Future) == 0 && i.Status == "normal" {
			i.Status = "insufficient"
		}
		for _, f := range i.Outlook.Future {
			if f.Risk {
				i.flag("forecast", fmt.Sprintf("%s 预估 %s，历史误差带 %s 至 %s，整体%s日目标 %s", f.Day, short(f.Value, m.Unit), short(f.Low, m.Unit), short(f.High, m.Unit), relative, short(*p.Target, m.Unit)))
				if i.Status != "alert" {
					i.Status = "watch"
				}
				break
			}
		}
	}
}

// Diagnose consumes only the authorized grouping sets produced by the
// dashboard executor. Older rows are used exclusively for the daily series.
func Diagnose(p Plan, dims []core.Dimension, current core.Result, extra, previous []core.Result, checks []Proof, older []core.Row, policy Policy) (Insight, error) {
	i := Insight{From: p.From, To: p.To, Scope: current.Scope, Policy: policy, Status: "insufficient", Drivers: []Breakdown{}, Signals: []Fact{}, Evidence: []Fact{}, Notes: []string{}, Outlook: Outlook{History: []Observation{}, Future: []ForecastPoint{}}}
	main, err := policy.Validate(current.Metrics)
	if err != nil {
		return i, err
	}
	var old core.Result
	if len(previous) > 0 {
		old = previous[0]
		expected := p.Window(p.Days())
		if old.Plan.From != expected.From || old.Plan.To != expected.To || old.Scope != current.Scope {
			return i, core.Conflict
		}
		i.PriorFrom, i.PriorTo = old.Plan.From, old.Plan.To
	}
	for _, m := range current.Metrics {
		v := movement(m, rat(current.Total[m.Key]), rat(old.Total[m.Key]))
		i.Metrics = append(i.Metrics, v)
		if v.Key == main.Key {
			i.Main = v
		}
	}
	periods := 1
	if len(previous) > 0 {
		periods++
	}
	if current.Limited || old.Limited || len(p.Sources) > 1 && len(checks) != periods || slices.ContainsFunc(checks, func(c Proof) bool { return !c.Full }) {
		i.Notes = append(i.Notes, "存在未匹配的关联键或结果未取全，暂停归因、预测与派发")
		return i, nil
	}
	if i.Main.Current == nil {
		i.Notes = append(i.Notes, "本期汇总无有效值，暂停归因、预测与派发")
		return i, nil
	}
	m := i.Main
	summary := m.Name + "本期 " + short(m.Current, m.Unit)
	if m.Previous != nil {
		summary += "，前期 " + short(m.Previous, m.Unit) + "，差额 " + short(m.Delta, m.deltaUnit())
	}
	i.fact("total", summary)
	if m.Previous != nil {
		for _, v := range extra {
			j := slices.IndexFunc(previous, func(prev core.Result) bool { return prev.Plan.Group == v.Plan.Group })
			d := slices.IndexFunc(dims, func(d core.Dimension) bool { return d.Key == v.Plan.Group })
			if j < 1 || d < 0 || v.Scope != current.Scope || previous[j].Scope != current.Scope {
				return i, core.Conflict
			}
			b := breakdown(p, main, dims[d], v, previous[j])
			i.Drivers = append(i.Drivers, b)
			i.driverFacts(b)
		}
	}
	i.Outlook = forecast(slices.Concat(older, old.Rows, current.Rows), p.To, policy)
	i.detect()
	return i, nil
}
