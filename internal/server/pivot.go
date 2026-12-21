package server

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"time"

	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// Each margin is evaluated by the metric engine. E.g. ROI cannot be
// re-created by summing or averaging already aggregated percentages.
type matrix struct {
	Rows         []any   `json:"rows"`
	Columns      []any   `json:"columns"`
	Cells        [][]any `json:"cells"`
	RowTotals    []any   `json:"rowTotals"`
	ColumnTotals []any   `json:"columnTotals"`
	Total        any     `json:"total"`
	Version      int64   `json:"version"`
}

func pivotData(rowKey, colKey, metric string, rows, cols, cells []core.Row, total core.Row) (matrix, error) {
	m := matrix{Rows: []any{}, Columns: []any{}, Cells: [][]any{}, RowTotals: []any{}, ColumnTotals: []any{}, Total: total[metric]}
	if len(cols) > 50 || len(rows) > 300 || len(cells) > 500 {
		return m, core.Bad("透视结果超过 50 列、300 行或 500 个分组，请缩短时间范围或筛选维度")
	}
	index := map[string]int{}
	keys := map[string]int{}
	for i, row := range rows {
		key := core.JSON(row[rowKey])
		if _, ok := index[key]; ok {
			return m, core.EngineDown
		}
		index[key] = i
		m.Rows = append(m.Rows, row[rowKey])
		m.Cells = append(m.Cells, make([]any, len(cols)))
		m.RowTotals = append(m.RowTotals, row[metric])
	}
	for j, col := range cols {
		key := core.JSON(col[colKey])
		if _, ok := keys[key]; ok {
			return m, core.EngineDown
		}
		keys[key] = j
		m.Columns = append(m.Columns, col[colKey])
		m.ColumnTotals = append(m.ColumnTotals, col[metric])
	}
	seen := map[[2]int]bool{}
	for _, cell := range cells {
		i, ok := index[core.JSON(cell[rowKey])]
		j, exists := keys[core.JSON(cell[colKey])]
		slot := [2]int{i, j}
		if !ok || !exists || seen[slot] {
			return m, core.EngineDown
		}
		m.Cells[i][j] = cell[metric]
		seen[slot] = true
	}
	return m, nil
}
func (a *App) pivot(r *request) (any, error) {
	var req struct {
		core.Plan
		Across  string `json:"across"`
		Version int64  `json:"version"`
		Export  bool   `json:"export"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if req.Export {
		r.Actor.Action = "bi:query:export"
	}
	if !r.Actor.Can(r.Actor.Action) {
		return nil, core.Denied
	}
	if req.Across == "" || req.Group == "" || req.Across == req.Group || len(req.Metrics) != 1 || req.Version < 1 {
		return nil, core.Bad("透视表需要一个指标和两个不同的维度")
	}
	if !a.limiter.Take("pivot:"+r.Actor.Login, 40, time.Minute) {
		return nil, core.Fail(429, "透视查询过于频繁")
	}
	if e := a.acquire(r.Ctx()); e != nil {
		return nil, e
	}
	defer a.releaseSlot()
	ctx, cancel := context.WithTimeout(r.Ctx(), 40*time.Second)
	defer cancel()
	db := r.DB.WithContext(ctx)
	if e := store.Fresh(db, r.Actor); e != nil {
		return nil, e
	}
	v, e := loadActive(db, req.Source, r.Actor)
	if e != nil {
		return nil, e
	}
	if req.Version != v.release.ID {
		return nil, core.Conflict
	}
	col := req.Plan
	col.Group = req.Across
	all := req.Plan
	all.Group = ""
	for _, p := range []core.Plan{req.Plan, col} {
		if e = p.Check(v.spec); e != nil {
			return nil, e
		}
	}
	r.Actor, e = v.raw.Bind(r.Actor, req.Plan, req.Across)
	if e != nil {
		return nil, e
	}
	cells, e := a.Rill.QueryAcross(ctx, req.Version, r.Actor, req.Plan, req.Across)
	if e != nil {
		return nil, e
	}
	rows, e := a.Rill.Query(ctx, req.Version, r.Actor, req.Plan)
	if e != nil {
		return nil, e
	}
	cols, e := a.Rill.Query(ctx, req.Version, r.Actor, col)
	if e != nil {
		return nil, e
	}
	total, e := a.Rill.Query(ctx, req.Version, r.Actor, all)
	if e != nil {
		return nil, e
	}
	var full core.Row
	if len(total) > 0 {
		full = total[0]
	}
	metric, _ := v.spec.Metric(req.Metrics[0])
	out, e := pivotData(req.Group, req.Across, metric.Key, rows, cols, cells, full)
	if e != nil {
		return nil, e
	}
	out.Version = v.release.ID
	action := "pivot"
	if req.Export {
		action = "pivot.export"
	}
	if e = r.Audit(db, action, fmt.Sprintf("%s v%d · %s · %s/%s", v.source.Name, v.release.ID, metric.Name, req.Group, req.Across)); e != nil {
		return nil, e
	}
	if e = freshQuery(db, r.Actor, req.Source, req.Version); e != nil {
		return nil, e
	}
	if req.Export {
		exportPivot(r.Writer, metric, out)
		return nil, nil
	}
	return out, nil
}
func exportPivot(w http.ResponseWriter, m core.Metric, v matrix) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=pivot.csv")
	_, _ = w.Write([]byte{0xef, 0xbb, 0xbf})
	out := csv.NewWriter(w)
	defer out.Flush()
	label := func(v any) string {
		if v == nil {
			return "未填写"
		}
		return safeCell(fmt.Sprint(v))
	}
	cell := func(v any) string {
		if v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}
	header := []string{label(m.Name + " " + m.Unit)}
	for _, x := range v.Columns {
		header = append(header, label(x))
	}
	_ = out.Write(append(header, "整体"))
	for i, x := range v.Rows {
		row := []string{label(x)}
		for _, y := range v.Cells[i] {
			row = append(row, cell(y))
		}
		_ = out.Write(append(row, cell(v.RowTotals[i])))
	}
	footer := []string{"整体"}
	for _, y := range v.ColumnTotals {
		footer = append(footer, cell(y))
	}
	_ = out.Write(append(footer, cell(v.Total)))
}
