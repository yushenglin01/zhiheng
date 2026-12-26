package server

import (
	"fmt"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/data"
	"zhiheng/internal/store"
)

func (a *App) relationship(r *request) (any, error) {
	var req struct {
		Other         int64    `json:"other"`
		Revision      int64    `json:"revision"`
		OtherRevision int64    `json:"otherRevision"`
		Keys          []string `json:"keys"`
		OtherKeys     []string `json:"otherKeys"`
	}
	if e := r.BindJSON(&req); e != nil {
		return nil, e
	}
	if req.Other <= 0 || req.Other == r.ID() {
		return nil, core.Bad("请选择另一份数据源进行关联检查")
	}
	for _, id := range []int64{r.ID(), req.Other} {
		if r.Token != nil || !r.Actor.MayManage(id, "data:source:preview") || !r.Actor.MayManage(id, "data:metric:security") {
			return nil, core.Denied
		}
	}
	if !a.limiter.Take("relationship:"+r.Actor.Login, 10, time.Minute) {
		return nil, core.Fail(429, "关联检查过于频繁")
	}
	load := func(id, revision int64) (data.Snapshot, error) {
		var snap store.Snapshot
		e := r.DB.Table("snapshots b").Select("b.payload").Joins("JOIN sources s ON s.id=b.source_id AND s.snapshot_id=b.id").Where("s.id=? AND s.revision=?", id, revision).Take(&snap).Error
		if e != nil {
			return data.Snapshot{}, core.Conflict
		}
		return data.Parse(snap.Payload)
	}
	l, e := load(r.ID(), req.Revision)
	if e != nil {
		return nil, e
	}
	other, e := load(req.Other, req.OtherRevision)
	if e != nil {
		return nil, e
	}
	out, e := data.CheckRelationship(l, other, req.Keys, req.OtherKeys)
	if e != nil {
		return nil, e
	}
	if e = store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	var n int64
	if e = r.DB.Model(&store.Source{}).Where("(id=? AND revision=?) OR (id=? AND revision=?)", r.ID(), req.Revision, req.Other, req.OtherRevision).Count(&n).Error; e != nil {
		return nil, e
	}
	if n != 2 {
		return nil, core.Conflict
	}
	return out, r.Audit(r.DB, "source.relationship", fmt.Sprintf("%d + %d · %d 对关联列", r.ID(), req.Other, len(req.Keys)))
}
