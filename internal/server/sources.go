package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/core"
	"zhiheng/internal/data"
	"zhiheng/internal/rill"
	"zhiheng/internal/store"
)

func (a *App) sources(r *request) (any, error) {
	// One snapshot of the active catalog, regardless of source count. Leave
	// connection settings, unpublished drafts and data payloads out of the query.
	var list []struct {
		ID, Revision, CurrentID                        int64
		Name, Kind, Spec, StartDay, EndDay             string
		UpdatedAt, AsOf                                time.Time
		RowCount, RefreshMinutes, WarnHours, StopHours int
		LastReadAt                                     *time.Time
	}
	q := r.DB.Table("sources s").
		Select("s.id,s.revision,s.current_id,s.name,s.kind,s.updated_at,s.refresh_minutes,s.warn_hours,s.stop_hours,s.last_read_at,r.spec,r.start_day,r.end_day,b.created_at AS as_of,b.row_count").
		Joins("LEFT JOIN releases r ON r.id=s.current_id LEFT JOIN snapshots b ON b.id=r.snapshot_id").Order("s.id")
	manage := r.Actor.Can("data:source:view") || r.Actor.Can("data:metric:view")
	if !manage {
		q = q.Where("s.current_id>0")
	}
	if e := q.Scan(&list).Error; e != nil {
		return nil, e
	}
	latest := map[int64]store.Release{}
	if manage && len(list) > 0 {
		var versions []store.Release
		if e := r.DB.Raw("SELECT DISTINCT ON(source_id) id,source_id,previous_id,phase,kind,detail,start_day,end_day,actor_id,created_at,updated_at FROM releases ORDER BY source_id,id DESC").Scan(&versions).Error; e != nil {
			return nil, e
		}
		for _, v := range versions {
			latest[v.SourceID] = v
		}
	}
	items := make([]obj, 0, len(list))
	for _, s := range list {
		editable := manage && (r.Actor.MayManage(s.ID, "data:source:view") || r.Actor.MayManage(s.ID, "data:metric:view"))
		if !editable && s.CurrentID == 0 {
			continue
		}
		row := obj{"editable": editable, "id": s.ID, "name": s.Name, "kind": s.Kind, "revision": s.Revision, "currentId": s.CurrentID, "updatedAt": s.UpdatedAt, "refreshMinutes": s.RefreshMinutes, "spec": core.Spec{Metrics: []core.Metric{}, Dimensions: []core.Dimension{}}}
		actions := []string{}
		if editable {
			for _, key := range []string{"data:source:view", "data:source:preview", "data:metric:view", "data:metric:draft", "data:metric:publish", "data:metric:security", "data:metric:rollback", "data:source:schedule", "data:source:refresh"} {
				if r.Actor.MayManage(s.ID, key) {
					actions = append(actions, key)
				}
			}
		}
		row["permissions"] = actions
		if s.CurrentID > 0 {
			var spec core.Spec
			if e := json.Unmarshal([]byte(s.Spec), &spec); e != nil {
				return nil, e
			}
			spec = spec.Catalog(r.Actor.WithAction("bi:query:execute"), s.ID)
			if len(spec.Metrics) == 0 && !editable {
				continue
			}
			row["spec"], row["from"], row["to"], row["asOf"] = spec, s.StartDay, s.EndDay, s.AsOf
			if editable {
				row["warnHours"], row["stopHours"], row["lastReadAt"] = s.WarnHours, s.StopHours, s.LastReadAt
				row["rowCount"] = s.RowCount
			}
		}
		if last, ok := latest[s.ID]; ok && editable {
			row["latest"] = last
		}
		items = append(items, row)
	}
	aliases := []obj{}
	if r.Actor.Can("data:source:preview") {
		keys := []string{}
		for key := range a.Cfg.Services.Sources {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, k := range keys {
			aliases = append(aliases, obj{"key": k, "name": a.Cfg.Services.Sources[k].Name})
		}
		var managed []store.PGConnection
		if e := r.DB.Omit("Secret").Where("active").Order("id").Find(&managed).Error; e != nil {
			return nil, e
		}
		for _, c := range managed {
			if a.registered(c) {
				target := a.Cfg.Services.Targets[c.Target]
				row := obj{"key": c.Alias, "name": c.Name}
				if target.Kind() != "postgres" {
					row["kind"] = target.Kind()
					row["database"] = target.Database
				}
				aliases = append(aliases, row)
			}
		}
	}
	return obj{"items": items, "aliases": aliases}, nil
}
func (a *App) preview(r *request) (any, error) {
	if !a.limiter.Take("preview", 60, time.Minute) {
		return nil, core.Fail(429, "请稍后预览")
	}
	var p data.Input
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	snap, e := a.readSnapshot(r.Ctx(), p)
	if e != nil {
		return nil, e
	}
	return snap, r.Audit(r.DB, "source.preview", p.Name)
}
func snapshot(tx *gorm.DB, id int64, snap data.Snapshot) (store.Snapshot, error) {
	h := fmt.Sprintf("%x", sha256.Sum256(snap.Raw))
	var x store.Snapshot
	err := tx.Select("id", "created_at").Where("source_id=? AND checksum=?", id, h).Order("id DESC").First(&x).Error
	if err == nil {
		return x, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return x, err
	}
	x = store.Snapshot{SourceID: id, Payload: snap.Raw, RowCount: snap.Rows, Checksum: h}
	return x, tx.Create(&x).Error
}
func createSource(tx *gorm.DB, p data.Input, snap data.Snapshot, by core.Actor) (store.Source, error) {
	now := time.Now()
	src := store.Source{LastReadAt: &now, Name: p.Name, Kind: p.Kind, Connection: p.Config(), Columns: core.JSON(snap.Columns), Draft: "{}", Revision: 1, CreatedBy: by.ID}
	if e := tx.Create(&src).Error; e != nil {
		return src, e
	}
	sn, e := snapshot(tx, src.ID, snap)
	if e != nil {
		return src, e
	}
	src.SnapshotID = sn.ID
	return src, tx.Save(&src).Error
}
func (a *App) addSource(r *request) (any, error) {
	var p data.Input
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	snap, e := a.readSnapshot(r.Ctx(), p)
	if e != nil {
		return nil, e
	}
	var src store.Source
	e = r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		var err error
		src, err = createSource(tx, p, snap, r.Actor)
		if err != nil {
			return err
		}
		return r.Audit(tx, "source.create", src.Name)
	})
	return src, e
}
func (a *App) source(r *request) (any, error) {
	var s store.Source
	if e := r.DB.First(&s, r.ID()).Error; e != nil {
		return nil, e
	}
	var columns []core.Column
	var draft core.Spec
	if e := json.Unmarshal([]byte(s.Columns), &columns); e != nil {
		return nil, e
	}
	if e := json.Unmarshal([]byte(s.Draft), &draft); e != nil {
		return nil, e
	}
	var sn store.Snapshot
	if e := r.DB.Select("row_count", "created_at").First(&sn, s.SnapshotID).Error; e != nil {
		return nil, e
	}
	history := []store.Release{}
	if e := r.DB.Where("source_id=?", s.ID).Order("id DESC").Limit(40).Find(&history).Error; e != nil {
		return nil, e
	}
	p, e := data.FromConfig(s.Connection)
	if e != nil {
		return nil, e
	}
	return obj{"source": s, "columns": columns, "draft": draft, "history": history, "rowCount": sn.RowCount, "asOf": sn.CreatedAt, "connection": p}, nil
}
func (a *App) release(r *request) (any, error) {
	var x store.Release
	e := r.DB.First(&x, r.ID()).Error
	if e == nil && !r.Actor.MayManage(x.SourceID, "data:source:view") && !r.Actor.MayManage(x.SourceID, "data:metric:view") {
		return nil, core.Denied
	}
	return x, e
}

type editSource struct {
	Revision  int64             `json:"revision"`
	Spec      *core.Spec        `json:"spec"`
	CSV       string            `json:"csv"`
	ReleaseID int64             `json:"releaseId"`
	Minutes   int               `json:"minutes"`
	Freshness *sourceThresholds `json:"freshness"`
}

func getSource(tx *gorm.DB, id, version int64) (store.Source, error) {
	var s store.Source
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&s, id).Error; e != nil {
		return s, e
	}
	if s.Revision != version {
		return s, core.Conflict
	}
	var n int64
	if e := tx.Model(&store.Release{}).Where("source_id=? AND phase IN ('pending','building')", s.ID).Count(&n).Error; e != nil {
		return s, e
	}
	if n > 0 {
		return s, core.Fail(409, "正在发布，请等待完成")
	}
	return s, nil
}
func (a *App) draft(r *request) (any, error)        { return a.editSource(r, "draft") }
func (a *App) publish(r *request) (any, error)      { return a.editSource(r, "publish") }
func (a *App) refresh(r *request) (any, error)      { return a.editSource(r, "refresh") }
func (a *App) rollback(r *request) (any, error)     { return a.editSource(r, "rollback") }
func (a *App) setFreshness(r *request) (any, error) { return a.editSource(r, "freshness") }
func (a *App) schedule(r *request) (any, error)     { return a.editSource(r, "schedule") }

func enqueue(tx *gorm.DB, s *store.Source, who core.Actor, spec string, snapshotID int64, kind string) (store.Release, error) {
	rel := store.Release{SourceID: s.ID, SnapshotID: snapshotID, PreviousID: s.CurrentID, Spec: spec, Phase: "pending", Kind: kind, ActorID: who.ID, ActorRevision: who.Revision}
	if e := tx.Create(&rel).Error; e != nil {
		return rel, e
	}
	s.Revision++
	return rel, tx.Save(s).Error
}
func (a *App) editSource(r *request, kind string) (any, error) {
	var p editSource
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var fresh data.Snapshot
	if kind == "refresh" {
		var original store.Source
		if e := r.DB.First(&original, r.ID()).Error; e != nil {
			return nil, e
		}
		if original.Revision != p.Revision {
			return nil, core.Conflict
		}
		in, e := data.FromConfig(original.Connection)
		if e != nil {
			return nil, e
		}
		in.CSV = p.CSV
		fresh, e = a.readSnapshot(r.Ctx(), in)
		if e != nil {
			return nil, e
		}
		if core.JSON(fresh.Columns) != original.Columns {
			return nil, core.Bad("字段名、顺序或类型发生变化，请新建数据源重新映射")
		}
	}
	var result any
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		s, e := getSource(tx, r.ID(), p.Revision)
		if e != nil {
			return e
		}
		var cols []core.Column
		if e = json.Unmarshal([]byte(s.Columns), &cols); e != nil {
			return e
		}
		spec := s.Draft
		sid := s.SnapshotID
		switch kind {
		case "freshness":
			if s.CurrentID == 0 || p.Freshness == nil || !p.Freshness.valid() {
				return core.Bad("请核对时效阈值，暂停派单时间不能早于提醒时间")
			}
			s.WarnHours, s.StopHours = p.Freshness.WarnHours, p.Freshness.StopHours
		case "schedule":
			if s.Kind == "csv" || s.CurrentID == 0 || p.Minutes < 0 || p.Minutes > 10080 || p.Minutes > 0 && p.Minutes < 15 {
				return core.Bad("仅已发布的数据库数据源支持 15 至 10080 分钟的刷新周期，0 为停用")
			}
			s.RefreshMinutes = p.Minutes
			s.RefreshDue = nil
			if p.Minutes > 0 {
				next := time.Now().Add(time.Duration(p.Minutes) * time.Minute)
				s.RefreshDue = &next
			}
		case "publish", "draft":
			if p.Spec == nil {
				return core.Bad("请提交指标定义")
			}
			if e = p.Spec.Validate(cols); e != nil {
				return e
			}
			// A publisher can issue the approved draft. Editing the mapping,
			// formula, field classification or audience is separately delegated.
			if !r.Actor.MayManage(s.ID, "data:metric:security") {
				var approved core.Spec
				if e = json.Unmarshal([]byte(s.Draft), &approved); e != nil {
					return e
				}
				if !sameDefinition(approved, *p.Spec) {
					return core.Fail(403, "修改指标映射与数据范围需要单独授权")
				}
			}
			s.Draft = core.JSON(p.Spec)
			spec = s.Draft
		case "refresh":
			sn, err := snapshot(tx, s.ID, fresh)
			if err != nil {
				return err
			}
			now := time.Now()
			s.LastReadAt = &now
			sid = sn.ID
			if s.CurrentID == 0 {
				s.SnapshotID = sid
				kind = "replace"
			} else {
				var active store.Release
				if e = tx.First(&active, s.CurrentID).Error; e != nil {
					return e
				}
				spec = active.Spec
			}
		case "rollback":
			if s.CurrentID == 0 || s.CurrentID == p.ReleaseID {
				return core.Bad("请选择历史成功版本")
			}
			var prior, now store.Release
			if err := tx.Where("source_id=? AND phase='ready'", s.ID).First(&prior, p.ReleaseID).Error; err != nil {
				return err
			}
			if err := tx.First(&now, s.CurrentID).Error; err != nil {
				return err
			}
			spec, e = safeRollback(prior.Spec, now.Spec)
			if e != nil {
				return e
			}
			s.Draft = spec
		}
		if kind == "draft" || kind == "schedule" || kind == "freshness" || kind == "replace" {
			s.Revision++
			if err := tx.Save(&s).Error; err != nil {
				return err
			}
			result = s
		} else {
			rel, err := enqueue(tx, &s, r.Actor, spec, sid, kind)
			if err != nil {
				return err
			}
			result = rel
		}
		return r.Audit(tx, "source."+kind, s.Name)
	})
	return result, e
}

// Allow corrections to display labels and help text without changing policy.
func sameDefinition(before, after core.Spec) bool {
	if core.JSON(before.Business) != core.JSON(after.Business) {
		return false
	}
	if len(before.Metrics) != len(after.Metrics) || len(before.Dimensions) != len(after.Dimensions) {
		return false
	}
	for i, m := range before.Metrics {
		m.Name = after.Metrics[i].Name
		m.Note = after.Metrics[i].Note
		if m != after.Metrics[i] {
			return false
		}
	}
	for i, d := range before.Dimensions {
		d.Name = after.Dimensions[i].Name
		if d != after.Dimensions[i] {
			return false
		}
	}
	return before.Date == after.Date && before.Owner == after.Owner && before.Dept == after.Dept && before.Audience == after.Audience && slices.Equal(before.Departments, after.Departments)
}

// Roll back computation only. Keep the live department mapping, current data,
// and the more restrictive visibility. A materially changed formula needs review.
func safeRollback(prev, live string) (string, error) {
	var p, n core.Spec
	if err := json.Unmarshal([]byte(prev), &p); err != nil {
		return "", err
	}
	if err := json.Unmarshal([]byte(live), &n); err != nil {
		return "", err
	}
	p.Audience, p.Departments = n.Audience, n.Departments
	p.Dept = n.Dept
	p.Owner = n.Owner
	p.Date = n.Date
	strict := func(a, b string) string {
		if a == "admin" || b == "admin" {
			return "admin"
		}
		if a == "manager" || b == "manager" {
			return "manager"
		}
		return "member"
	}
	for i, m := range p.Metrics {
		v, ok := n.Metric(m.Key)
		if !ok || !v.SameFormula(m) {
			p.Metrics[i].Level = "admin"
		} else {
			p.Metrics[i].Level = strict(v.Level, m.Level)
		}
	}
	for i, d := range p.Dimensions {
		v, ok := n.Dimension(d.Key)
		if !ok {
			p.Dimensions[i].Level = "admin"
		} else {
			p.Dimensions[i].Level = strict(v.Level, d.Level)
		}
	}
	return core.JSON(p), nil
}
func (a *App) loadData(db *gorm.DB, x store.Release) ([]byte, string, string, error) {
	var ss store.Snapshot
	var s store.Source
	var spec core.Spec
	var cols []core.Column
	if e := db.Select("columns").First(&s, x.SourceID).Error; e != nil {
		return nil, "", "", e
	}
	if e := db.First(&ss, "id=? AND source_id=?", x.SnapshotID, x.SourceID).Error; e != nil {
		return nil, "", "", e
	}
	if e := json.Unmarshal([]byte(x.Spec), &spec); e != nil {
		return nil, "", "", e
	}
	if e := json.Unmarshal([]byte(s.Columns), &cols); e != nil {
		return nil, "", "", e
	}
	if fmt.Sprintf("%x", sha256.Sum256(ss.Payload)) != ss.Checksum {
		return nil, "", "", core.Bad("快照校验失败")
	}
	return data.Encode(data.Snapshot{Columns: cols, Raw: ss.Payload}, spec)
}
func (a *App) feed(w http.ResponseWriter, req *http.Request) {
	id, e := strconv.ParseInt(req.PathValue("id"), 10, 64)
	if e != nil || !hmac.Equal([]byte(a.Rill.FileKey(id)), []byte(req.PathValue("key"))) {
		http.NotFound(w, req)
		return
	}
	db := a.DB.WithContext(req.Context())
	var x store.Release
	if db.Where("phase='building' OR (phase='ready' AND id IN (SELECT current_id FROM sources))").First(&x, id).Error != nil {
		http.NotFound(w, req)
		return
	}
	b, _, _, e := a.loadData(db, x)
	if e != nil {
		w.WriteHeader(500)
		return
	}
	rill.ServeCSV(w, req, b, x.CreatedAt)
}
func (a *App) build(ctx context.Context, x store.Release, s store.Source) error {
	var spec core.Spec
	var cols []core.Column
	if e := json.Unmarshal([]byte(x.Spec), &spec); e != nil {
		return e
	}
	if e := json.Unmarshal([]byte(s.Columns), &cols); e != nil {
		return e
	}
	if e := a.Rill.Build(ctx, x.ID, spec, cols); e != nil {
		return e
	}
	smoke := core.Actor{ID: 1, Login: "validator", Name: "发布检查", Role: "admin", Dept: "系统", Active: true, Revision: 1}
	for i := 0; i < len(spec.Metrics); i += 8 {
		p := core.Plan{Source: s.ID, From: x.EndDay, To: x.EndDay}
		for _, m := range spec.Metrics[i:min(i+8, len(spec.Metrics))] {
			p.Metrics = append(p.Metrics, m.Key)
		}
		smoke.Filter = &core.RowFilter{All: true, Fields: p.Metrics}
		if _, e := a.Rill.Query(ctx, x.ID, smoke, p); e != nil {
			return e
		}
	}
	return nil
}
