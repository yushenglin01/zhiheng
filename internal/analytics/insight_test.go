package analytics

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"testing"
	"time"
	"zhiheng/internal/core"
)

func series(n int, f func(int) any) []core.Row {
	rows := make([]core.Row, n)
	t := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for j := range rows {
		rows[j] = core.Row{"day": t.AddDate(0, 0, j).Format(time.DateOnly), "calc2": f(j)}
	}
	return rows
}

func paradox() (Plan, []core.Dimension, core.Result, []core.Result, []core.Result, Policy) {
	p := Plan{Design: Design{From: "2026-12-08", To: "2026-12-14", Compare: true, Formulas: []Formula{
		{Name: "净收入", Op: "difference", Left: "paid", Right: "refund"},
		{Name: "回报率", Op: "percent", Left: "paid", Right: "spend"},
	}}}
	d := []core.Dimension{{Key: "k1", Name: "渠道"}}
	ms := []core.Metric{{Key: "spend", Agg: "sum"}, {Key: "paid", Agg: "sum"}, {Key: "refund", Agg: "sum"}, {Key: "calc1", Name: "净收入", Agg: "difference", Unit: "元"}, {Key: "calc2", Name: "回报率", Agg: "ratio", Unit: "%"}}
	row := func(k string, s, g, r, n, v any) core.Row {
		return core.Row{"k1": k, "spend": s, "paid": g, "refund": r, "calc1": n, "calc2": v}
	}
	days := series(14, func(j int) any {
		if j < 7 {
			return 136
		}
		return 111
	})
	now := core.Result{Plan: core.Plan{Group: "day", From: p.From, To: p.To}, Total: row("", 100000, 111000, 5549.96, 105450.04, 111), Rows: days[7:], Metrics: ms}
	old := core.Result{Plan: core.Plan{Group: "day", From: "2026-12-01", To: "2026-12-07"}, Total: row("", 100000, 136000, 6800, 129200, 136), Rows: days[:7], Metrics: ms}
	a, b := now, old
	a.Plan.Group, b.Plan.Group = "k1", "k1"
	a.Rows = []core.Row{row("搜索", 30000, 48000, 2400, 45600, 160), row("视频", 70000, 63000, 3149.96, 59850.04, 90)}
	b.Rows = []core.Row{row("搜索", 80000, 120000, 6000, 114000, 150), row("视频", 20000, 16000, 800, 15200, 80)}
	return p, d, now, []core.Result{a}, []core.Result{old, b}, Policy{Metric: "calc2", Limit: 25, Direction: "down", Horizon: 7, Outlier: true}
}
func TestParadoxAndNetReconcile(t *testing.T) {
	p, d, c, x, z, q := paradox()
	i, err := Diagnose(p, d, c, x, z, nil, nil, q)
	if err != nil || i.Status != "alert" || len(i.Signals) != 1 || i.Signals[0].ID != "period" || len(i.Drivers) != 1 || len(i.Outlook.Future) != 7 {
		t.Fatal(err, core.JSON(i))
	}
	b := i.Drivers[0]
	if b.Mode != "rate" || len(b.Rows) != 2 || fmt.Sprint(i.Main.Change) != "-25" || fmt.Sprint(b.Mix) != "-35" || fmt.Sprint(b.Within) != "10" {
		t.Fatal(core.JSON(b))
	}
	if fmt.Sprint(b.Rows[0].Mix) != "-77.5" || fmt.Sprint(b.Rows[0].Within) != "5.5" ||
		fmt.Sprint(b.Rows[1].Mix) != "42.5" || fmt.Sprint(b.Rows[1].Within) != "4.5" {
		t.Fatal(core.JSON(b))
	}
	if fmt.Sprint(b.Fixed) != "146" || fmt.Sprint(b.Rows[0].PreviousBase) != "80000" || fmt.Sprint(b.Rows[0].CurrentBase) != "30000" {
		t.Fatal("previous shares applied to current rates", core.JSON(b))
	}
	q.Metric = "calc1"
	q.Limit = 18
	i, err = Diagnose(p, d, c, x, z, nil, nil, q)
	if err != nil || i.Status != "alert" || i.Drivers[0].Mode != "additive" || fmt.Sprint(i.Main.Delta) != "-23749.96" || fmt.Sprint(i.Drivers[0].Rows[0].Effect) != "-68400" || fmt.Sprint(i.Drivers[0].Rows[1].Effect) != "44650.04" {
		t.Fatal(err, core.JSON(i))
	}
}
func TestConservativeAttribution(t *testing.T) {
	p, d, c, x, z, q := paradox()
	x[0].Rows[0]["k1"] = "新渠道"
	i, e := Diagnose(p, d, c, x, z, nil, nil, q)
	if e != nil || i.Drivers[0].Mode != "rate" || len(i.Drivers[0].Rows) != 3 || i.Drivers[0].Fixed != nil {
		t.Fatal(e, core.JSON(i))
	}
	for _, r := range i.Drivers[0].Rows {
		if r.Presence != "both" && (fmt.Sprint(r.Within) != "0" || r.Delta != nil) {
			t.Fatal(r)
		}
	}
	for _, v := range []any{nil, 0, -5, 15} {
		x[0].Rows[0]["spend"] = v
		i, e = Diagnose(p, d, c, x, z, nil, nil, q)
		if e != nil || i.Drivers[0].Mode != "compare" || i.Drivers[0].Rows[0].Effect != nil || i.Drivers[0].Mix != nil || i.Drivers[0].Fixed != nil || i.Drivers[0].Rows[0].PreviousBase != nil {
			t.Fatal(v, e, core.JSON(i))
		}
	}
	p.Sources = []Ref{{ID: 1}, {ID: 2}}
	i, e = Diagnose(p, d, c, x, z, []Proof{{Full: true}, {Full: false}}, nil, q)
	if e != nil || i.Triggered() || i.Status != "insufficient" || len(i.Drivers) != 0 || len(i.Outlook.Future) != 0 || len(i.Evidence) != 0 {
		t.Fatal(e, core.JSON(i))
	}
	p.Sources = nil
	z[0].Scope = "different"
	if _, e = Diagnose(p, d, c, x, z, nil, nil, q); e == nil {
		t.Fatal("mixed scopes")
	}
}
func TestNonAdditiveAndTail(t *testing.T) {
	p, d, c, x, z, _ := paradox()
	m := c.Metrics[0]
	m.Agg = "distinct"
	if b := breakdown(p, m, d[0], x[0], z[1]); b.Mode != "compare" || b.Rows[0].Effect != nil {
		t.Fatal(b)
	}
	m.Agg = "sum"
	x[0].Rows = nil
	z[1].Rows = nil
	for j := 1; j <= 12; j++ {
		x[0].Rows = append(x[0].Rows, core.Row{"k1": fmt.Sprint(j), "spend": j})
		z[1].Rows = append(z[1].Rows, core.Row{"k1": fmt.Sprint(j), "spend": 1})
	}
	x[0].Total["spend"] = 78
	z[1].Total["spend"] = 12
	b := breakdown(p, m, d[0], x[0], z[1])
	if b.Mode != "additive" || len(b.Rows) != 9 || b.Count != 12 || b.Rows[8].Presence != "rest" || fmt.Sprint(b.Rows[8].Effect) != "6" {
		t.Fatal(b)
	}
}
func TestBacktestAndRisk(t *testing.T) {
	target := 71.0
	q := Policy{Metric: "calc2", Direction: "down", Limit: 100, Horizon: 7, Target: &target}
	y := series(30, func(i int) any { return 100 - i })
	slices.Reverse(y)
	f := forecast(y, "2026-12-30", q)
	if len(f.Future) != 7 || f.Future[0].Value != 70 || f.Future[0].Day != "2026-12-31" || f.Future[6].Value != 64 || f.Future[6].Tests != 17 || f.Future[6].MAE != 0 || !f.Future[6].Risk {
		t.Fatal(f)
	}
	i := Insight{Policy: q, Main: Movement{Unit: "%", Change: 0}, Outlook: f}
	i.detect()
	if i.Status != "watch" || len(i.Signals) != 1 || i.Signals[0].ID != "forecast" {
		t.Fatal(i)
	}
	weekly := series(28, func(i int) any { return (i % 7) * (i % 7) })
	f = forecast(weekly, "2026-12-28", q)
	if len(f.Future) != 7 || f.Future[0].Model != "上周同日" || f.Future[2].MAE != 0 || f.Future[2].Value != 4 {
		t.Fatal(f)
	}
	// A long lead without three historical tests cannot alert.
	short := forecast(weekly[:14], "2026-12-14", q)
	if short.Future[6].Tests != 1 || short.Future[6].Risk {
		t.Fatal(short)
	}
	weekly[16]["calc2"] = nil
	if f = forecast(weekly, "2026-12-28", q); len(f.Future) > 0 || len(f.History) != 11 || f.Reason == "" {
		t.Fatal(f)
	}
	if f = forecast(append(weekly, weekly[0]), "2026-12-28", q); len(f.Future) > 0 || f.Reason == "" {
		t.Fatal(f)
	}
}
func TestFlagsAndPolicy(t *testing.T) {
	p, d, c, x, z, q := paradox()
	for _, bad := range []Policy{{}, {Metric: "calc2", Direction: "down", Limit: 0, Horizon: 7}, {Metric: "calc2", Direction: "up", Limit: 0.1, Horizon: 8}, {Metric: "calc2", Direction: "up", Limit: math.NaN(), Horizon: 7}} {
		if _, e := bad.Validate(c.Metrics); e == nil {
			t.Fatal(bad)
		}
	}
	q.Direction = "up"
	q.Limit = 10
	c.Rows[6]["calc2"] = 155
	i, err := Diagnose(p, d, c, x, z, nil, nil, q)
	if err != nil || len(i.Signals) != 1 || i.Signals[0].ID != "outlier" {
		t.Fatal(err, i)
	}
	c.Rows[6]["calc2"] = 120
	i, err = Diagnose(p, d, c, x, z, nil, nil, q)
	if err != nil || i.Triggered() {
		t.Fatal(err, i)
	}
	n := movement(core.Metric{}, big.NewRat(-20, 1), big.NewRat(-10, 1))
	if fmt.Sprint(n.Change) != "-100" {
		t.Fatal(n)
	}
	n = movement(core.Metric{}, big.NewRat(2, 1), new(big.Rat))
	if n.Change != nil {
		t.Fatal(n)
	}
	c.Total["calc2"] = nil
	i, err = Diagnose(p, d, c, x, z, nil, nil, q)
	if err != nil || i.Status != "insufficient" || i.Triggered() {
		t.Fatal(err, i)
	}
}
func TestForecastOnDecimalTargetCannotTrigger(t *testing.T) {
	target := 9.986
	q := Policy{Metric: "calc2", Direction: "down", Target: &target, Horizon: 1}
	values := series(14, func(j int) any { return fmt.Sprintf("%.3f", 10-float64(j)/1000) })
	f := forecast(values, "2026-12-14", q)
	if len(f.Future) != 1 || f.Future[0].Risk || f.Future[0].MAE != 0 || f.Future[0].Value != target {
		t.Fatal(f.Future)
	}
	higher := 9.98600001
	q.Target = &higher
	if f = forecast(values, "2026-12-14", q); !f.Future[0].Risk {
		t.Fatal(f.Future)
	}
}

func TestDailyThresholdsAreInclusiveAtDecimalBoundary(t *testing.T) {
	prior := []float64{8, 9, 9, 10, 11, 11, 12}
	for _, last := range []float64{14.447799, 14.4478, 14.447801} {
		if dailyDeviation(prior, last, 10, big.NewRat(1, 100), true) != (last > 14.4478) {
			t.Errorf("the three-MAD boundary must be strict, got %v", last)
		}
	}
	for _, c := range []struct {
		unit, direction      string
		base, current, limit float64
		trigger              bool
	}{
		{"%", "up", 10, 10.1, 0.1, true},
		{"%", "down", 10, 9.9, 0.1, true},
		{"%", "down", 10, 9.900001, 0.1, false},
		{"元", "up", 10, 10.1, 1, true},
		{"元", "down", 10, 9.900001, 1, false},
		{"元", "up", 0, 20, 10, false},
	} {
		i := Insight{Policy: Policy{Outlier: true, Direction: c.direction, Limit: c.limit}, Main: Movement{Unit: c.unit, Change: 0}}
		for range 7 {
			i.Outlook.History = append(i.Outlook.History, Observation{Value: c.base})
		}
		i.Outlook.History = append(i.Outlook.History, Observation{Value: c.current})
		i.detect()
		if i.Triggered() != c.trigger {
			t.Error(c, i.Status)
		}
	}
}

func TestReleasedRateUsesOnlySelectedMatchingOperands(t *testing.T) {
	p, dims, _, x, z, _ := paradox()
	keys := map[string]string{"spend": "s1_spend", "paid": "s1_paid", "calc2": "s1_rate"}
	for _, v := range []*core.Result{&x[0], &z[1]} {
		for j, m := range v.Metrics {
			if k := keys[m.Key]; k != "" {
				v.Metrics[j].Key = k
			}
		}
		for _, r := range append([]core.Row{v.Total}, v.Rows...) {
			for before, after := range keys {
				r[after] = r[before]
				delete(r, before)
			}
		}
	}
	p.Metrics = []string{"s1_spend", "s1_paid", "s1_rate"}
	p.Formulas = nil
	rate := core.Metric{Key: "rate", Field: "c3", Denom: "c4", Agg: "ratio", Unit: "%"}
	n := core.Metric{Key: "paid", Field: "c3", Agg: "sum", Divisor: 100}
	d := core.Metric{Key: "spend", Field: "c4", Agg: "sum", Divisor: 100}
	check := func(want string) {
		t.Helper()
		view := p.WithReleasedRates([]core.Spec{{Metrics: []core.Metric{n, d, rate}}})
		if core.JSON(view) != core.JSON(p) {
			t.Fatal("physical fields or bindings leaked")
		}
		b := breakdown(view, x[0].Metrics[4], dims[0], x[0], z[1])
		if b.Mode != want || want == "rate" && fmt.Sprint(b.Mix) != "-35" {
			t.Fatal(core.JSON(b))
		}
	}
	check("rate")
	d.Divisor = 1
	check("compare")
	d.Divisor = 100
	rate.WhereField = "c6"
	rate.WhereValue = "成功"
	check("compare")
	n.WhereField, n.WhereValue = rate.WhereField, rate.WhereValue
	d.WhereField, d.WhereValue = rate.WhereField, rate.WhereValue
	check("rate")
	p.Metrics = p.Metrics[1:]
	check("compare")
}
