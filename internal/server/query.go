package server

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type current struct {
	source   store.Source
	release  store.Release
	spec     core.Spec
	raw      core.Spec
	snapshot store.Snapshot
}

func loadActive(db *gorm.DB, id int64, user core.Actor) (current, error) {
	var v current
	if id < 1 {
		return v, core.Bad("请选择数据源")
	}
	if e := db.First(&v.source, id).Error; e != nil {
		return v, e
	}
	if v.source.CurrentID == 0 {
		return v, core.Fail(409, "请先发布数据源指标")
	}
	if e := db.First(&v.release, v.source.CurrentID).Error; e != nil {
		return v, e
	}
	if e := db.Select("id,created_at,row_count").First(&v.snapshot, v.release.SnapshotID).Error; e != nil {
		return v, e
	}
	if e := json.Unmarshal([]byte(v.release.Spec), &v.spec); e != nil {
		return v, e
	}
	v.raw = v.spec
	v.spec = v.raw.Catalog(user, id)
	if len(v.spec.Metrics) == 0 {
		return v, core.Denied
	}
	return v, nil
}

// List metadata (including saved searches) must respect the current
// data-source audience even after a release revokes an entire department.
func visibleCatalog(db *gorm.DB, actor core.Actor) (map[int64]core.Spec, []int64, error) {
	var rows []struct {
		ID   int64
		Spec string
	}
	// Employee and workflow selectors use the first available source. Match
	// /sources even when PG chooses a different join plan after a restore.
	if err := db.Table("sources s").Select("s.id,r.spec").Joins("JOIN releases r ON r.id=s.current_id").Order("s.id").Scan(&rows).Error; err != nil {
		return nil, nil, err
	}
	specs := make(map[int64]core.Spec, len(rows))
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		var spec core.Spec
		if err := json.Unmarshal([]byte(row.Spec), &spec); err != nil {
			return nil, nil, err
		}
		spec = spec.Catalog(actor, row.ID)
		if len(spec.Metrics) > 0 {
			specs[row.ID] = spec
			ids = append(ids, row.ID)
		}
	}
	return specs, ids, nil
}

func freshQuery(db *gorm.DB, actor core.Actor, source, version int64) error {
	if e := store.Fresh(db, actor); e != nil {
		return e
	}
	var n int64
	if e := db.Model(&store.Source{}).Where("id=? AND current_id=?", source, version).Count(&n).Error; e != nil {
		return e
	}
	if n != 1 {
		return core.Conflict
	}
	return nil
}

// Each dashboard may start three parallel requests. Buffer short bursts,
// but keep a hard bound on both active calls and queued HTTP requests.
func (a *App) acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case a.querySlots <- struct{}{}:
		return nil
	default:
	}
	busy := core.Fail(429, "取数繁忙，请稍后重试")
	select {
	case a.queryQueue <- struct{}{}:
		defer func() { <-a.queryQueue }()
	default:
		return busy
	}
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	select {
	case a.querySlots <- struct{}{}:
		return nil
	case <-timer.C:
		return busy
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (a *App) releaseSlot() { <-a.querySlots }

func (a *App) execute(ctx context.Context, who core.Actor, p core.Plan, expected int64) (core.Result, error) {
	var out core.Result
	if e := a.acquire(ctx); e != nil {
		return out, e
	}
	defer a.releaseSlot()
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	db := a.DB.WithContext(ctx)
	if e := store.Fresh(db, who); e != nil {
		return out, e
	}
	v, e := loadActive(db, p.Source, who)
	if e != nil {
		return out, e
	}
	if expected > 0 && v.release.ID != expected {
		return out, core.Conflict
	}
	if e = p.Check(v.spec); e != nil {
		return out, e
	}
	who, e = v.raw.Bind(who, p, "")
	if e != nil {
		return out, e
	}
	out = core.Result{Plan: p, SourceName: v.source.Name, Version: v.release.ID, Scope: who.ScopeName(), AsOf: v.snapshot.CreatedAt, Total: core.Row{}}
	if who.Admin() {
		out.Scope = "全部部门"
	}
	var ns []string
	for _, k := range p.Metrics {
		m, _ := v.spec.Metric(k)
		out.Metrics = append(out.Metrics, m)
		ns = append(ns, m.Name)
	}
	out.Title = strings.Join(ns, "、")
	rows, e := a.Rill.Query(ctx, v.release.ID, who, p)
	if e != nil {
		return out, e
	}
	if len(rows) > 500 {
		rows = rows[:500]
		out.Limited = true
	}
	out.Rows = rows
	if p.Group != "" {
		p.Group = ""
		rows, e = a.Rill.Query(ctx, v.release.ID, who, p)
		if e != nil {
			return out, e
		}
	}
	if len(rows) > 0 {
		out.Total = rows[0]
	}
	return out, freshQuery(db, who, p.Source, v.release.ID)
}
func (a *App) query(r *request) (any, error) {
	var req struct {
		core.Plan
		Version int64 `json:"version"`
		Export  bool  `json:"export"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if r.Token != nil && (req.Export || !slices.Contains(r.Token.SourceIDs, req.Source)) {
		return nil, core.Denied
	}
	if req.Export {
		r.Actor.Action = "bi:query:export"
	}
	if !r.Actor.Can(r.Actor.Action) {
		return nil, core.Denied
	}
	if !a.limiter.Take("query:"+r.Actor.Login, 100, time.Minute) {
		return nil, core.Fail(429, "查询过于频繁")
	}
	result, e := a.execute(r.Ctx(), r.Actor, req.Plan, req.Version)
	if e != nil {
		return nil, e
	}
	action := "query"
	if req.Export {
		action = "export"
	}
	if e = r.Audit(r.DB, action, fmt.Sprintf("%s v%d · %s · %s—%s", result.SourceName, result.Version, result.Title, req.From, req.To)); e != nil {
		return nil, e
	}
	if e = freshQuery(r.DB, r.Actor, req.Source, result.Version); e != nil {
		return nil, e
	}
	if req.Export {
		if result.Limited {
			return nil, core.Bad("导出超过 500 行，请先缩小筛选范围")
		}
		sendCSV(r.Writer, result)
		return nil, nil
	}
	return result, nil
}
func safeCell(s string) string {
	p := strings.TrimLeft(s, " \t\r\n")
	if p != "" && strings.ContainsRune("+-=@", rune(p[0])) {
		return "'" + s
	}
	return s
}
func sendCSV(w http.ResponseWriter, result core.Result) {
	w.Header().Set("Content-Disposition", "attachment; filename=analysis.csv")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	_, _ = w.Write([]byte{0xef, 0xbb, 0xbf})
	cw := csv.NewWriter(w)
	defer cw.Flush()
	var head []string
	if result.Plan.Group != "" {
		head = append(head, "分组")
	}
	for _, m := range result.Metrics {
		head = append(head, safeCell(m.Name+" "+m.Unit))
	}
	_ = cw.Write(head)
	for _, r := range result.Rows {
		var rec []string
		if key := result.Plan.Group; key != "" {
			if r[key] == nil {
				rec = append(rec, "")
			} else {
				rec = append(rec, safeCell(fmt.Sprint(r[key])))
			}
		}
		for _, m := range result.Metrics {
			v := ""
			if r[m.Key] != nil {
				v = fmt.Sprint(r[m.Key])
			}
			rec = append(rec, v)
		}
		_ = cw.Write(rec)
	}
}
