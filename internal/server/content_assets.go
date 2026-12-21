package server

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/editorial"
	"zhiheng/internal/extensions"
	"zhiheng/internal/store"
)

type contentImage struct {
	ID        int64     `json:"id"`
	OwnerID   int64     `json:"-"`
	Digest    string    `json:"-"`
	Width     int       `json:"width"`
	Height    int       `json:"height"`
	Body      []byte    `json:"body,omitempty"`
	CreatedAt time.Time `json:"-"`
}

func postImages(tx *gorm.DB, owner int64, s editorial.Story, body bool) ([]contentImage, error) {
	out := []contentImage{}
	if len(s.Images) == 0 {
		return out, nil
	}
	ids := []int64{}
	for _, im := range s.Images {
		ids = append(ids, im.ID)
	}
	q := tx.Where("owner_id=? AND id IN ?", owner, ids)
	if !body {
		q = q.Select("id,width,height").Clauses(clause.Locking{Strength: "KEY SHARE"})
	}
	if e := q.Find(&out).Error; e != nil {
		return nil, e
	}
	if len(out) != len(ids) {
		return nil, core.Fail(403, "配图无效或未授权，请重新选择")
	}
	if body {
		for _, im := range out {
			if im.Digest != extensions.Digest(im.Body) {
				return nil, core.Conflict
			}
		}
	}
	return out, nil
}
func (a *App) addIllustration(r *request) (any, error) {
	if !a.limiter.Take("editor-image:"+r.Actor.Login, 12, time.Minute) {
		return nil, core.Fail(429, "图片上传过于频繁")
	}
	var p struct {
		MediaID int64  `json:"mediaId"`
		Data    string `json:"data"`
		Consent bool   `json:"consent"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !p.Consent || p.MediaID < 0 || (p.MediaID == 0) == (p.Data == "") {
		return nil, core.Bad("请确认配图有使用权限，并选择一张图片")
	}
	var data []byte
	var err error
	var job mediaJob
	fromJob := func(db *gorm.DB) error {
		if e := mediaOwner(db, r.Actor).Where("kind IN ('image','edit') AND state='succeeded'").First(&job, p.MediaID).Error; e != nil {
			return e
		}
		_, e := a.mediaScope(db, r.Actor, job, "export")
		return e
	}
	if p.MediaID != 0 {
		if e := fromJob(r.DB); e != nil {
			return nil, e
		}
		if data, err = readAsset(r.DB, p.MediaID); err != nil {
			return nil, err
		}
	} else if data, err = base64.StdEncoding.Strict().DecodeString(p.Data); err != nil {
		return nil, core.Bad("无效的图像内容")
	}
	data, w, h, e := editorial.Raster(data)
	if e != nil {
		return nil, e
	}
	im := contentImage{OwnerID: r.Actor.ID, Body: data, Digest: extensions.Digest(data), Width: w, Height: h, CreatedAt: time.Now()}
	e = r.manage(func(tx *gorm.DB) error {
		if p.MediaID != 0 {
			if e := fromJob(tx); e != nil {
				return e
			}
		}
		var used int64
		if e := tx.Model(&contentImage{}).Where("owner_id=?", r.Actor.ID).Select("coalesce(sum(octet_length(body)),0)").Scan(&used).Error; e != nil {
			return e
		}
		var match []contentImage
		if e := tx.Where("owner_id=? AND digest=?", r.Actor.ID, im.Digest).Select("id").Limit(1).Find(&match).Error; e != nil {
			return e
		}
		if len(match) == 1 {
			im.ID = match[0].ID
			if e := tx.Model(&im).UpdateColumn("created_at", time.Now()).Error; e != nil {
				return e
			}
		} else {
			if used+int64(len(data)) > 256<<20 {
				return core.Bad("个人稿件配图总量达到 256 MiB，请联系管理员")
			}
			if e := tx.Create(&im).Error; e != nil {
				return e
			}
		}
		return r.Audit(tx, "content.image", fmt.Sprintf("配图 #%d · 多媒体 #%d", im.ID, p.MediaID))
	})
	return im, e
}

func (a *App) contentDetail(r *request) (any, error) {
	var revision int64
	if q := r.Query("version"); q != "" {
		v, e := strconv.ParseInt(q, 10, 64)
		if e != nil || v < 1 {
			return nil, core.Bad("版本号无效")
		}
		revision = v
	}
	return a.postData(r, revision, false)
}
func (a *App) exportPost(r *request) (any, error) {
	var in revisionBody
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if in.Revision < 1 {
		return nil, core.Bad("缺少发布版本")
	}
	return a.postData(r, in.Revision, true)
}
func (a *App) postData(r *request, version int64, export bool) (any, error) {
	var result obj
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		var p contentPost
		if e := tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&p, r.ID()).Error; e != nil {
			return e
		}
		if !p.visible(r.Actor) {
			return core.Missing
		}
		mine := p.owner(r.Actor)
		spec := p.Spec
		if export {
			if p.State != "published" || version != p.Revision {
				return core.Conflict
			}
		} else if version > 0 {
			if !mine {
				return core.Denied
			}
			var v contentVersion
			if e := tx.Where("post_id=? AND revision=?", p.ID, version).Take(&v).Error; e != nil {
				return e
			}
			spec = v.Spec
		}
		docs, e := contentDocs(tx, r.Actor, spec.Sources, !mine || export)
		if e != nil {
			return e
		}
		stale := false
		materials := []obj{}
		for i, d := range docs {
			if d.Revision != spec.Sources[i].Revision {
				stale = true
			}
			materials = append(materials, obj{"id": d.ID, "title": d.Title, "revision": d.Revision})
		}
		images, e := postImages(tx, p.OwnerID, spec, true)
		if e != nil {
			return e
		}
		history := []contentVersion{}
		if mine && !export {
			if e := tx.Where("post_id=?", p.ID).Omit("Spec").Order("revision DESC").Limit(80).Find(&history).Error; e != nil {
				return e
			}
		}
		report := editorial.Report{Warnings: []string{}, Blocks: []string{}}
		review := p.mayReview(r.Actor)
		if !mine && p.State == "published" {
			p.Detail = ""
		}
		if !export && mine {
			report, e = editorialCheck(tx, r.Actor, spec, p.ID)
			if e != nil {
				return e
			}
		} else if !export && review && p.State != "published" {
			policy, e := contentStyle(tx, 0)
			if e != nil {
				return e
			}
			report = spec.Check(policy.Style.Avoid, nil)
		}
		if export {
			if e := r.Audit(tx, "content.export", fmt.Sprintf("稿件 #%d · 版本 %d", p.ID, p.Revision)); e != nil {
				return e
			}
		}
		result = obj{"post": p, "own": mine, "review": review, "spec": spec, "images": images, "sources": materials, "history": history, "report": report, "stale": stale}
		return store.Fresh(tx, r.Actor)
	})
	return result, err
}

func (a *App) contentMaterials(r *request) (any, error) {
	if !r.Actor.Can("knowledge:document:view") {
		return nil, core.Denied
	}
	u := r.Actor
	u.Action = "knowledge:document:view"
	q := visibleDocs(r.DB, u)
	if word := r.Query("q"); word != "" {
		if !core.Text(word, 80) {
			return nil, core.Bad("请缩短搜索词")
		}
		q = q.Where("strpos(lower(title),lower(?))>0 OR strpos(lower(body),lower(?))>0", word, word)
	}
	var docs []store.Document
	if e := q.Select("id,title,revision,left(body,300) AS body").Order("updated_at DESC").Limit(30).Find(&docs).Error; e != nil {
		return nil, e
	}
	items := []obj{}
	for _, v := range docs {
		items = append(items, obj{"id": v.ID, "revision": v.Revision, "title": v.Title, "excerpt": editorial.Excerpt(v.Body)})
	}
	return items, nil
}

func (a *App) ideas(r *request) (any, error) {
	u := r.Actor
	prefs, e := contentStyle(r.DB, u.ID)
	if e != nil {
		return nil, e
	}
	var recent []string
	if e := r.DB.Model(&contentPost{}).Where("owner_id=? AND dept=? AND state<>'archived' AND updated_at>now()-interval '30 days'", u.ID, u.Dept).Order("id DESC").Limit(200).Pluck("title_key", &recent).Error; e != nil {
		return nil, e
	}
	out := []obj{}
	add := func(title, source string, id, rev int64) {
		title = editorial.Clip(title, 60)
		k := editorial.Key(title)
		if slices.Contains(recent, k) {
			return
		}
		recent = append(recent, k)
		out = append(out, obj{"title": title, "origin": source, "id": id, "revision": rev})
	}
	if u.Can("knowledge:document:view") {
		u.Action = "knowledge:document:view"
		var docs []store.Document
		if e := visibleDocs(r.DB, u).Select("id,title,revision").Order("updated_at DESC").Limit(8).Find(&docs).Error; e != nil {
			return nil, e
		}
		for _, d := range docs {
			add(d.Title+"，团队最常遇到的三个问题", "近期知识", d.ID, d.Revision)
		}
	}
	for _, topic := range prefs.Style.Topics {
		add(topic+"的变化、原因与下一步", "个人方向", 0, 0)
	}
	for _, x := range []string{"本周运营复盘与下周安排", "新同事入门清单", "一次跨部门协作的经验与教训"} {
		add(x, "编辑建议", 0, 0)
	}
	return out, nil
}
