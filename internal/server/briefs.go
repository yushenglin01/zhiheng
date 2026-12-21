package server

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/store"
)

func (a *App) libraryRoutes(api *gin.RouterGroup) {
	a.wikiRoutes(api)
	api.POST("/knowledge/import", a.wrap("ai:library:import", a.importPages))
	api.POST("/knowledge/ocr", a.wrap("ai:library:ocr", a.readRaster))
	api.GET("/knowledge/folders", a.wrap("ai:library:sync", a.folders))
	api.POST("/knowledge/folders/:alias", a.wrap("ai:library:sync", a.folderChange))
	api.GET("/knowledge/glossary", a.wrap("ai:library:index", a.glossaryRead))
	api.PUT("/knowledge/glossary", a.wrap("ai:library:index", a.glossarySave))
	api.GET("/documents/:id/page", a.wrap("knowledge:document:search", a.sourceEvidence))
	api.POST("/documents/import-preview", a.wrap("ai:library:import", a.docxPreview))
	g := api.Group("/knowledge/briefs")
	for _, v := range []struct {
		method, path string
		handler      endpoint
	}{
		{"GET", "", a.briefs}, {"POST", "", a.saveBrief}, {"GET", "/:id", a.readBrief},
		{"PUT", "/:id", a.saveBrief}, {"DELETE", "/:id", a.deleteBrief},
		{"POST", "/:id/refresh", a.refreshBrief}, {"GET", "/materials", a.materials},
	} {
		g.Handle(v.method, v.path, a.wrap("ai:library:curate", v.handler))
	}
}

func (a *App) docxPreview(r *request) (any, error) {
	if !a.limiter.Take("docx:"+r.Actor.Login, 15, time.Minute) {
		return nil, core.Fail(429, "文档预览过于频繁")
	}
	var p struct {
		Content string `json:"content"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if len(p.Content) > base64.StdEncoding.EncodedLen(office.MaxUpload) {
		return nil, core.Bad("文档大小超过 3 MiB")
	}
	raw, e := base64.StdEncoding.DecodeString(p.Content)
	if e != nil {
		return nil, core.Bad("文档编码无效")
	}
	body, e := office.ReadDOCX(raw)
	if e != nil {
		return nil, e
	}
	if e := store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	return obj{"body": body}, r.Audit(r.DB, "document.preview", "DOCX")
}

type brief struct {
	ID        int64       `json:"id"`
	OwnerID   int64       `json:"-"`
	Title     string      `json:"title"`
	Focus     string      `json:"focus"`
	Materials []reference `gorm:"serializer:json" json:"materials"`
	Remote    bool        `json:"remote"`
	Revision  int64       `json:"revision"`
	CreatedAt time.Time   `json:"createdAt"`
	UpdatedAt time.Time   `json:"updatedAt"`
}

func (brief) TableName() string { return "knowledge_briefs" }

func (a *App) briefs(r *request) (any, error) {
	rows := []brief{}
	e := r.DB.Where("owner_id=?", r.Actor.ID).Order("updated_at DESC").Limit(80).Find(&rows).Error
	return rows, e
}
func (a *App) materials(r *request) (any, error) {
	var out []struct {
		ID       int64  `json:"id"`
		Revision int64  `json:"revision"`
		Dept     string `json:"department"`
		Title    string `json:"title"`
	}
	q := visibleDocs(r.DB, r.Actor).Select("id,revision,dept,title")
	if word := strings.TrimSpace(r.Query("q")); word != "" {
		if !core.Text(word, 100) {
			return nil, core.Bad("检索词太长")
		}
		q = q.Where("strpos(lower(title),lower(?))>0", word)
	}
	e := q.Order("updated_at DESC").Limit(100).Scan(&out).Error
	if out == nil {
		return []any{}, e
	}
	return out, e
}
func briefDocuments(tx *gorm.DB, u core.Actor, refs []reference, check, body bool) ([]store.Document, error) {
	if len(refs) < 1 || len(refs) > 12 {
		return nil, core.Bad("请选择 1 到 12 篇资料")
	}
	ids := []int64{}
	for _, ref := range refs {
		if ref.ID < 1 || ref.Revision < 1 || slices.Contains(ids, ref.ID) {
			return nil, core.Bad("请移除重复或无效的文档")
		}
		ids = append(ids, ref.ID)
	}
	var rows []store.Document
	q := visibleDocs(tx, u).Where("id IN ?", ids)
	if !body {
		q = q.Select("id,revision")
	}
	if e := q.Find(&rows).Error; e != nil {
		return nil, e
	}
	if len(rows) != len(refs) {
		return nil, core.Fail(403, "有资料已删除或不可见，请重新选择")
	}
	ordered := make([]store.Document, len(refs))
	for i, ref := range refs {
		for _, d := range rows {
			if d.ID != ref.ID {
				continue
			}
			if check && ref.Revision != d.Revision {
				return nil, core.Fail(409, "来源有新版本，请先更新引用再阅读")
			}
			ordered[i] = d
		}
	}
	return ordered, nil
}
func (a *App) briefRemote(u core.Actor) (core.Actor, bool) {
	grants := []core.Grant{}
	for _, g := range u.Access.Grants {
		if g.Has("ai:library:curate") && g.Has("knowledge:document:search") {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 || a.Cfg.Services.Knowledge.Endpoint == "" {
		return u, false
	}
	accessSet, e := access.Compile(grants, u.Access.Limits)
	if e != nil {
		return u, false
	}
	u.Access = accessSet
	u.Action = "knowledge:document:search"
	if g, ok := a.Cfg.Services.Knowledge.Scopes[u.Dept+"/"+u.Role]; !ok || g.Key == "" || len(g.Bases) == 0 {
		return u, false
	}
	return knowledgeIdentity(u)
}
func (a *App) saveBrief(r *request) (any, error) {
	var p struct {
		Title     string      `json:"title"`
		Focus     string      `json:"focus"`
		Revision  int64       `json:"revision"`
		Materials []reference `json:"materials"`
		Remote    bool        `json:"remote"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 80) || (p.Focus != "" || p.Remote) && !core.Text(p.Focus, 100) {
		return nil, core.Bad("请填写专题标题，远程检索还需填写主题词")
	}
	if p.Remote {
		if _, ok := a.briefRemote(r.Actor); !ok {
			return nil, core.Denied
		}
	}
	var v brief
	e := r.manage(func(tx *gorm.DB) error {
		if _, e := briefDocuments(tx, r.Actor, p.Materials, true, false); e != nil {
			return e
		}
		if r.ID() > 0 {
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", r.Actor.ID).First(&v, r.ID()).Error; e != nil {
				return e
			}
			if v.Revision != p.Revision {
				return core.Conflict
			}
		} else {
			if p.Revision != 0 {
				return core.Conflict
			}
			var n int64
			if e := tx.Model(&brief{}).Where("owner_id=?", r.Actor.ID).Count(&n).Error; e != nil {
				return e
			}
			if n >= 80 {
				return core.Bad("每人最多保留 80 个专题")
			}
			v.OwnerID = r.Actor.ID
		}
		v.Title = p.Title
		v.Focus = p.Focus
		v.Materials = p.Materials
		v.Remote = p.Remote
		v.Revision++
		if e := tx.Clauses(clause.Returning{}).Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "knowledge.brief.save", fmt.Sprintf("#%d · v%d · %d", v.ID, v.Revision, len(v.Materials)))
	})
	return v, e
}
func (a *App) readBrief(r *request) (any, error) {
	var v brief
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&v, r.ID()).Error; e != nil {
		return nil, e
	}
	docs, e := briefDocuments(r.DB, r.Actor, v.Materials, true, true)
	if e != nil {
		return nil, e
	}
	var hits []agent.Hit
	for _, d := range docs {
		hits = append(hits, agent.BriefHit(d.ID, d.Revision, d.Title, d.Body, v.Focus))
	}
	var warning string
	if v.Remote {
		if !a.limiter.Take("knowledge:"+r.Actor.Login, 40, time.Minute) {
			return nil, core.Fail(429, "请求过于频繁")
		}
		u, ok := a.briefRemote(r.Actor)
		if !ok {
			return nil, core.Denied
		}
		remote, e := agent.Search(r.Ctx(), a.Cfg.Services, u, v.Focus)
		if e != nil {
			warning = "未能获取内网 WeKnora 资料，仅展示本地引用"
		} else {
			hits = append(hits, remote...)
		}
	}
	readings, topics := agent.Readings(v.Focus, hits)
	// A second check after a potentially slow network call protects against
	// concurrent changes to source documents, membership or the selection itself.
	if _, e := briefDocuments(r.DB, r.Actor, v.Materials, true, false); e != nil {
		return nil, e
	}
	var n int64
	if e := r.DB.Model(&brief{}).Where("id=? AND owner_id=? AND revision=?", v.ID, r.Actor.ID, v.Revision).Count(&n).Error; e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, core.Conflict
	}
	if e := store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if e := r.Audit(r.DB, "knowledge.brief.read", fmt.Sprintf("#%d · v%d", v.ID, v.Revision)); e != nil {
		return nil, e
	}
	return obj{"brief": v, "items": hits, "readings": readings, "topics": topics, "warning": warning}, nil
}
func (a *App) refreshBrief(r *request) (any, error) {
	var p revisionBody
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var v brief
	e := r.manage(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", r.Actor.ID).First(&v, r.ID()).Error; e != nil {
			return e
		}
		if v.Revision != p.Revision {
			return core.Conflict
		}
		docs, e := briefDocuments(tx, r.Actor, v.Materials, false, false)
		if e != nil {
			return e
		}
		for i, d := range docs {
			v.Materials[i].Revision = d.Revision
		}
		v.Revision++
		if e := tx.Clauses(clause.Returning{}).Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "knowledge.brief.refresh", fmt.Sprintf("#%d · v%d", v.ID, v.Revision))
	})
	return v, e
}
func (a *App) deleteBrief(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, revision int64) error {
		res := tx.Where("owner_id=? AND revision=?", r.Actor.ID, revision).Delete(&brief{}, r.ID())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "knowledge.brief.delete", fmt.Sprint(r.ID()))
	})
}
