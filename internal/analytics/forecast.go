package analytics

import (
	"math"
	"math/big"
	"slices"
	"time"

	"zhiheng/internal/core"
)

// Intervals are descriptive backtest errors, not probability estimates.
// A horizon with very few examples can be displayed but cannot dispatch work.
type ForecastPoint struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
	Low   float64 `json:"low"`
	High  float64 `json:"high"`
	MAE   float64 `json:"mae"`
	Tests int     `json:"tests"`
	Model string  `json:"model"`
	Risk  bool    `json:"risk"`
}
type Observation struct {
	Day   string  `json:"day"`
	Value float64 `json:"value"`
}
type Outlook struct {
	History []Observation   `json:"history"`
	Future  []ForecastPoint `json:"future"`
	Reason  string          `json:"reason,omitempty"`
}

// Compute each rolling fit once and reuse it across the seven leads.
// Keep the source decimals exact until the final public values. Even a
// tiny rounding error can otherwise place an entire band past a target.
type weekFit struct {
	observed    []*big.Rat
	mean, slope *big.Rat
}

func fitWeeks(y []*big.Rat) []weekFit {
	weeks := make([]weekFit, len(y)-6)
	for i := range weeks {
		week := y[i : i+7]
		sum, weighted := new(big.Rat), new(big.Rat)
		for j, v := range week {
			sum.Add(sum, v)
			weighted.Add(weighted, new(big.Rat).Mul(v, big.NewRat(int64(j-3), 1)))
		}
		// Least squares centered at the middle day. Sum of squared offsets is 28.
		weeks[i] = weekFit{week, sum.Quo(sum, big.NewRat(7, 1)), weighted.Quo(weighted, big.NewRat(28, 1))}
	}
	return weeks
}

var predictors = []struct {
	name     string
	estimate func(weekFit, int) *big.Rat
}{
	{"最近值", func(w weekFit, _ int) *big.Rat { return w.observed[6] }},
	{"上周同日", func(w weekFit, h int) *big.Rat { return w.observed[h-1] }},
	{"七日均值", func(w weekFit, _ int) *big.Rat { return w.mean }},
	{"七日趋势", func(w weekFit, h int) *big.Rat {
		return add(w.mean, new(big.Rat).Mul(w.slope, big.NewRat(int64(3+h), 1)))
	}},
}

func median(values []float64) float64 {
	v := slices.Clone(values)
	slices.Sort(v)
	return (v[(len(v)-1)/2] + v[len(v)/2]) / 2
}

func beyond(value, limit float64, direction string) bool {
	if direction == "down" {
		return value < limit
	}
	return value > limit
}

// Backtest every lead separately, with the same rolling origins for every
// candidate. At origin t, neither tomorrow nor an intermediate day of a
// multi-day forecast may enter that candidate's training window.
func predict(weeks []weekFit, lead int) ForecastPoint {
	tests := len(weeks) - lead
	var minSum *big.Rat
	var best ForecastPoint
	for _, m := range predictors {
		errors := make([]*big.Rat, tests)
		sum := new(big.Rat)
		for t := range tests {
			actual := weeks[t+lead].observed[6]
			errors[t] = magnitude(diff(actual, m.estimate(weeks[t], lead)))
			sum.Add(sum, errors[t])
		}
		if minSum != nil && sum.Cmp(minSum) >= 0 {
			continue
		}
		minSum = sum
		slices.SortFunc(errors, (*big.Rat).Cmp)
		radius := errors[(9*tests-1)/10] // nearest-rank 90th percentile
		v := m.estimate(weeks[len(weeks)-1], lead)
		best = ForecastPoint{Tests: tests, Model: m.name}
		best.Value, _ = v.Float64()
		best.Low, _ = diff(v, radius).Float64()
		best.High, _ = add(v, radius).Float64()
		best.MAE, _ = new(big.Rat).Quo(sum, big.NewRat(int64(tests), 1)).Float64()
	}
	return best
}

// Use a contiguous, fully observed tail only. Missing ratios (for instance
// zero spend) are not observations and must never be filled with zero.
func forecast(rows []core.Row, end string, p Policy) Outlook {
	out := Outlook{History: []Observation{}, Future: []ForecastPoint{}}
	last, err := time.Parse(time.DateOnly, end)
	if err != nil {
		out.Reason = "数据日期无效"
		return out
	}
	byDay := map[string]any{}
	for _, row := range rows {
		d, ok := row["day"].(string)
		if _, dup := byDay[d]; !ok || dup {
			out.Reason = "日期缺失或重复，已暂停预测"
			return out
		}
		byDay[d] = row[p.Metric]
	}
	var y []*big.Rat
	for i := 0; i < 90; i++ {
		day := last.AddDate(0, 0, -i).Format(time.DateOnly)
		n := rat(byDay[day])
		if n == nil {
			break
		}
		f, _ := n.Float64()
		if !finite(f) {
			break
		}
		y = append(y, n)
		out.History = append(out.History, Observation{day, f})
	}
	slices.Reverse(y)
	slices.Reverse(out.History)
	if len(y) < 14 {
		out.Reason = "至少需要截至期末连续 14 天的有效日值，缺失值不补零"
		return out
	}
	weeks := fitWeeks(y)
	for h := 1; h <= p.Horizon; h++ {
		pt := predict(weeks, h)
		if !finite(pt.Low) || !finite(pt.High) || !finite(pt.MAE) {
			out.Reason = "日值超出可预测范围"
			out.Future = []ForecastPoint{}
			break
		}
		pt.Day = last.AddDate(0, 0, h).Format(time.DateOnly)
		if p.Target != nil && pt.Tests >= 3 {
			pt.Risk = beyond(pt.Low, *p.Target, p.Direction) && beyond(pt.High, *p.Target, p.Direction)
		}
		out.Future = append(out.Future, pt)
	}
	return out
}
func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
