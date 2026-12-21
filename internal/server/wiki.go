package server

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/wiki"
)

type wikiBook struct {
	ID          int64       `json:"id"`
	OwnerID     int64       `json:"-"`
	Title       string      `json:"title"`
	Focus       string      `json:"focus"`
	Materials   []reference `gorm:"serializer:json" json:"materials"`
	Revision    int64       `json:"revision"`
	AutoRefresh bool        `json:"autoRefresh"`
	IndexedAt   time.Time   `json:"indexedAt"`
	CreatedAt   time.Time   `json:"createdAt"`
	UpdatedAt   time.Time   `json:"updatedAt"`
}
type wikiEntry struct {
	ID        int64       `json:"id"`
	BookID    int64       `json:"-"`
	Revision  int64       `json:"revision"`
	Action    string      `json:"action"`
	PageKey   string      `json:"pageKey,omitempty"`
	Note      string      `json:"note,omitempty"`
	Materials []reference `gorm:"serializer:json" json:"-"`
	CreatedAt time.Time   `json:"createdAt"`
}

func (wikiEntry) TableName() string { return "wiki_history" }
func (a *App) wikiRoutes(api *gin.RouterGroup) {
	g := api.Group("/knowledge/wiki")
	a.labRoutes(g, api)
	g.GET("/:id/sharing", a.wrap("ai:library:share", a.wikiShareSettings))
	g.PUT("/:id/sharing", a.wrap("ai:library:share", a.wikiShareSave))
	g.GET("/team", a.wrap("ai:library:collaborate", a.sharedList))
	g.GET("/:id/team", a.wrap("ai:library:collaborate", a.sharedRead))
	g.POST("/:id/team", a.wrap("ai:library:collaborate", a.sharedEdit))
	g.DELETE("/:id/team", a.wrap("ai:library:collaborate", a.sharedEdit))
	for _, op := range []struct {
		m, path string
		fn      endpoint
	}{
		{"GET", "", a.wikiList}, {"GET", "/:id", a.wikiRead}, {"POST", "", a.wikiSave}, {"PUT", "/:id", a.wikiSave}, {"POST", "/:id/note", a.wikiNote}, {"POST", "/:id/refresh", a.wikiRefresh}, {"DELETE", "/:id", a.wikiRemove},
	} {
		g.Handle(op.m, op.path, a.wrap("ai:library:curate", op.fn))
	}
	g.POST("/:id/dispatch", a.wrap("ai:library:push", a.wikiDispatch))
	g.GET("/outbox", a.wrap("ai:library:push|ai:library:approve", a.wikiOutbox))
	g.GET("/outbox/:id", a.wrap("ai:library:push|ai:library:approve", a.wikiPayload))
	g.POST("/outbox/:id", a.wrap("ai:library:push|ai:library:approve", a.wikiDecision))
}
func (b *wikiBook) save(tx *gorm.DB, action, key, note string) error {
	if b.ID > 0 && (action == "automatic" || action == "catalog" || action == "refresh") {
		if e := tx.Model(&wikiArticle{}).Where("book_id=? AND materials_hash<>? AND NOT archived", b.ID, b.materialsKey()).Update("needs_review", true).Error; e != nil {
			return e
		}
	}
	b.Revision++
	b.IndexedAt = time.Now()
	if e := tx.Save(b).Error; e != nil {
		return e
	}
	if action == "automatic" || action == "refresh" || action == "catalog" {
		if e := tx.Model(&wikiRecipe{}).Where("book_id=? AND recipe->>'auto'='true'", b.ID).Update("last_key", "").Error; e != nil {
			return e
		}
	}
	if e := tx.Model(&wikiDispatch{}).Where("book_id=? AND status='pending'", b.ID).Update("status", "expired").Error; e != nil {
		return e
	}
	return tx.Create(&wikiEntry{BookID: b.ID, Revision: b.Revision, Materials: b.Materials, Action: action, PageKey: key, Note: note}).Error
}
func (b *wikiBook) get(tx *gorm.DB, r *request, rev int64) error {
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("owner_id=?", r.Actor.ID).First(b, r.ID()).Error; e != nil {
		return e
	}
	if b.Revision != rev {
		return core.Conflict
	}
	return nil
}
func (a *App) wikiList(r *request) (any, error) {
	items := []wikiBook{}
	if e := r.DB.Where("owner_id=?", r.Actor.ID).Order("updated_at DESC").Limit(50).Find(&items).Error; e != nil {
		return nil, e
	}
	return obj{"items": items, "targets": a.wikiTargets(r.Actor)}, nil
}
func (a *App) wikiSave(r *request) (any, error) {
	var p struct {
		Title       string      `json:"title"`
		Focus       string      `json:"focus"`
		Materials   []reference `json:"materials"`
		AutoRefresh bool        `json:"autoRefresh"`
		Revision    int64       `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 80) || !core.Text(p.Focus, 80) {
		return nil, core.Bad("请填写名称和整理主题，各不超过 80 字")
	}
	var b wikiBook
	e := r.manage(func(tx *gorm.DB) error {
		if _, e := briefDocuments(tx, r.Actor, p.Materials, true, false); e != nil {
			return e
		}
		if r.Request.Method == "PUT" {
			if e := b.get(tx, r, p.Revision); e != nil {
				return e
			}
		} else {
			var count int64
			if e := tx.Model(&b).Where("owner_id=?", r.Actor.ID).Count(&count).Error; e != nil {
				return e
			}
			if count >= 50 {
				return core.Bad("个人 Wiki 最多 50 个知识集合")
			}
			b.OwnerID = r.Actor.ID
		}
		b.Title = p.Title
		b.Focus = p.Focus
		b.Materials = p.Materials
		b.AutoRefresh = p.AutoRefresh
		if e := b.save(tx, "catalog", "", ""); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.catalog", fmt.Sprintf("#%d v%d", b.ID, b.Revision))
	})
	return b, e
}
func (a *App) wikiRead(r *request) (any, error) {
	var b wikiBook
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&b, r.ID()).Error; e != nil {
		return nil, e
	}
	docs, e := briefDocuments(r.DB, r.Actor, b.Materials, true, true)
	if e != nil {
		return nil, e
	}
	notes := map[string]string{}
	var entries []wikiEntry
	if e := r.DB.Where("book_id=? AND materials=?::jsonb AND page_key<>'' AND revision<=?", b.ID, core.JSON(b.Materials), b.Revision).Select("DISTINCT ON (page_key) *").Order("page_key, revision DESC").Find(&entries).Error; e != nil {
		return nil, e
	}
	for _, v := range entries {
		notes[v.PageKey] = v.Note
	}
	log := []wikiEntry{}
	if e := r.DB.Where("book_id=? AND revision<=?", b.ID, b.Revision).Select("id,revision,created_at,action").Order("revision DESC").Limit(60).Find(&log).Error; e != nil {
		return nil, e
	}
	graph := wiki.Build(docs, b.Focus, notes)
	var count int64
	if e := r.DB.Model(&wikiBook{}).Where("id=? AND revision=?", b.ID, b.Revision).Count(&count).Error; e != nil {
		return nil, e
	}
	if count != 1 {
		return nil, core.Conflict
	}
	if _, e := briefDocuments(r.DB, r.Actor, b.Materials, true, false); e != nil {
		return nil, e
	}
	if e := store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if e := r.Audit(r.DB, "wiki.read", fmt.Sprintf("#%d v%d", b.ID, b.Revision)); e != nil {
		return nil, e
	}
	return obj{"book": b, "index": graph, "documents": docs, "history": log}, nil
}
func (a *App) wikiNote(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Key      string `json:"key"`
		Note     string `json:"note"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var b wikiBook
	e := r.manage(func(tx *gorm.DB) error {
		if e := b.get(tx, r, p.Revision); e != nil {
			return e
		}
		docs, e := briefDocuments(tx, r.Actor, b.Materials, true, true)
		if e != nil {
			return e
		}
		if _, ok := wiki.Build(docs, b.Focus, nil).Find(p.Key); !ok {
			return core.Bad("条目不存在")
		}
		if e := wiki.ValidateNote(p.Note, len(docs)); e != nil {
			return e
		}
		if e := b.save(tx, "note", p.Key, strings.TrimSpace(p.Note)); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.note", fmt.Sprintf("#%d v%d", b.ID, b.Revision))
	})
	return b, e
}
func (b *wikiBook) updateSources(tx *gorm.DB, u core.Actor, manual bool) error {
	docs, e := briefDocuments(tx, u, b.Materials, false, false)
	if e != nil {
		return e
	}
	refs := make([]reference, len(docs))
	for i, d := range docs {
		refs[i] = reference{d.ID, d.Revision}
	}
	if !slices.Equal(refs, b.Materials) {
		b.Materials = refs
		action := "automatic"
		if manual {
			action = "refresh"
		}
		return b.save(tx, action, "", "")
	}
	return tx.Model(b).UpdateColumn("indexed_at", time.Now()).Error
}
func (a *App) wikiRefresh(r *request) (any, error) {
	var p revisionBody
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	var b wikiBook
	e := r.manage(func(tx *gorm.DB) error {
		if e := b.get(tx, r, p.Revision); e != nil {
			return e
		}
		if e := b.updateSources(tx, r.Actor, true); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.refresh", fmt.Sprint(b.ID))
	})
	return b, e
}
func (a *App) wikiRemove(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		var b wikiBook
		if e := b.get(tx, r, rev); e != nil {
			return e
		}
		if e := tx.Model(&wikiDispatch{}).Where("book_id=? AND status='pending'", b.ID).Update("status", "cancelled").Error; e != nil {
			return e
		}
		if e := tx.Delete(&b).Error; e != nil {
			return e
		}
		return r.Audit(tx, "wiki.remove", fmt.Sprint(b.ID))
	})
}
func (a *App) maintainWiki(db *gorm.DB) error {
	if e := db.Exec(`UPDATE wiki_dispatches SET status=CASE WHEN status='pending' THEN 'expired' ELSE 'uncertain' END,updated_at=now() WHERE (status='sending' AND updated_at<now()-interval '2 minutes') OR (status='pending' AND created_at<now()-interval '1 day')`).Error; e != nil {
		return e
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var books []wikiBook
		if e := tx.Where("auto_refresh AND indexed_at < now()-interval '1 minute'").Order("indexed_at").Limit(8).Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Find(&books).Error; e != nil {
			return e
		}
		for _, b := range books {
			var u store.User
			if e := tx.First(&u, b.OwnerID).Error; e != nil {
				return e
			}
			e := access.Resolve(tx, &u.Actor)
			u.Action = "ai:library:curate"
			if e == nil && u.Can(u.Action) {
				e = b.updateSources(tx, u.Actor, false)
			} else {
				e = core.Denied
			}
			if e != nil {
				status, _ := core.Public(e)
				if status != 403 && status != 404 {
					return e
				}
				if e := tx.Model(&b).UpdateColumn("auto_refresh", false).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
