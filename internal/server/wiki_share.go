package server

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/wiki"
)

var categories = []string{"overview", "glossary", "procedure", "risk", "figures", "decisions", "faq", "source", "entity"}

type wikiRights struct {
	Read   []string `json:"read"`
	Write  []string `json:"write"`
	Delete []string `json:"delete"`
}

func (s wikiRights) valid() bool {
	if len(s.Read) == 0 || len(s.Read) > len(categories) || !unique(s.Read) || !unique(s.Write) || !unique(s.Delete) {
		return false
	}
	for _, v := range s.Read {
		if !slices.Contains(categories, v) {
			return false
		}
	}
	for _, set := range [][]string{s.Write, s.Delete} {
		for _, v := range set {
			if !slices.Contains(s.Read, v) {
				return false
			}
		}
	}
	return true
}
func (s *wikiRights) union(other wikiRights) {
	add := func(to *[]string, items []string) {
		for _, v := range items {
			if !slices.Contains(*to, v) {
				*to = append(*to, v)
			}
		}
	}
	add(&s.Read, other.Read)
	add(&s.Write, other.Write)
	add(&s.Delete, other.Delete)
}

type wikiGrant struct {
	ID            int64      `json:"-"`
	BookID        int64      `json:"-"`
	OwnerRevision int64      `json:"-"`
	MaterialsHash string     `json:"-"`
	SubjectID     int64      `json:"subjectId,omitempty"`
	Department    string     `json:"department,omitempty"`
	AgentID       int64      `json:"agentId,omitempty"`
	AgentRevision int64      `json:"-"`
	Rights        wikiRights `json:"rights" gorm:"serializer:json;type:jsonb"`
}

func (wikiGrant) TableName() string { return "wiki_memberships" }

type wikiArticle struct {
	ManagedKey    string        `json:"managedKey,omitempty"`
	PrivatePage   bool          `json:"privatePage,omitempty"`
	Edited        bool          `json:"edited"`
	Archived      bool          `json:"archived"`
	NeedsReview   bool          `json:"needsReview"`
	Evidence      []wiki.Source `json:"evidence,omitempty" gorm:"serializer:json"`
	ID            int64         `json:"id"`
	BookID        int64         `json:"-"`
	MaterialsHash string        `json:"-"`
	Category      string        `json:"category"`
	Title         string        `json:"title"`
	Body          string        `json:"body"`
	Revision      int64         `json:"revision"`
	AuthorID      int64         `json:"authorId"`
	AuthorName    string        `json:"authorName"`
	UpdatedAt     time.Time     `json:"updatedAt"`
	CreatedAt     time.Time     `json:"createdAt"`
}

func (wikiArticle) TableName() string   { return "wiki_articles" }
func (b wikiBook) materialsKey() string { return tokenHash(core.JSON(b.Materials)) }
func (a *App) wikiShareSettings(r *request) (any, error) {
	var b wikiBook
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&b, r.ID()).Error; e != nil {
		return nil, e
	}
	list := []wikiGrant{}
	if e := r.DB.Where("book_id=?", b.ID).Order("id").Find(&list).Error; e != nil {
		return nil, e
	}
	stale := slices.ContainsFunc(list, func(v wikiGrant) bool {
		return v.MaterialsHash != b.materialsKey() || v.OwnerRevision != r.Actor.Revision
	})
	return obj{"members": list, "revision": b.Revision, "stale": stale}, nil
}
func (a *App) wikiShareSave(r *request) (any, error) {
	var p struct {
		Revision int64       `json:"revision"`
		Members  []wikiGrant `json:"members"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Members == nil || len(p.Members) > 60 {
		return nil, core.Bad("每个知识库最多设置 60 条授权")
	}
	var b wikiBook
	e := r.manage(func(tx *gorm.DB) error {
		if e := b.get(tx, r, p.Revision); e != nil {
			return e
		}
		if len(p.Members) > 0 {
			if _, e := briefDocuments(tx, r.Actor, b.Materials, true, false); e != nil {
				return e
			}
			if _, e := briefDocuments(tx, r.Actor.WithAction("knowledge:document:search"), b.Materials, true, false); e != nil {
				return e
			}
		}
		seen := map[string]bool{}
		for i := range p.Members {
			g := &p.Members[i]
			if g.SubjectID < 0 || g.AgentID < 0 || (g.SubjectID > 0) == (g.Department != "") || !g.Rights.valid() {
				return core.Bad("请指定一个账号或部门，写入、删除只能授予可读的页面类型")
			}
			key := core.JSON([]any{g.SubjectID, g.Department, g.AgentID})
			if seen[key] {
				return core.Bad("相同对象和员工不能重复授权")
			}
			seen[key] = true
			if g.SubjectID > 0 {
				var u store.User
				if g.SubjectID == r.Actor.ID || tx.Select("id,dept").Where("active").First(&u, g.SubjectID).Error != nil || !r.Actor.Admin() && u.Dept != r.Actor.Dept {
					return core.Denied
				}
			} else {
				var dept department
				if !r.Actor.Admin() && g.Department != r.Actor.Dept || g.Department == "" || tx.Where("dept_key=? AND active", g.Department).First(&dept).Error != nil {
					return core.Denied
				}
			}
			if g.AgentID > 0 {
				var emp assistant
				if !agentAllowed(r.Actor, g.AgentID, "ai:agent:run") || tx.Where("active").First(&emp, g.AgentID).Error != nil {
					return core.Denied
				}
				if !a.wikiEmployee(tx, r.Actor, emp, b) {
					return core.Denied
				}
				g.AgentRevision = emp.Revision
			}
			g.BookID = b.ID
			g.OwnerRevision = r.Actor.Revision
			g.MaterialsHash = b.materialsKey()
		}
		if e := tx.Where("book_id=?", b.ID).Delete(&wikiGrant{}).Error; e != nil {
			return e
		}
		if len(p.Members) > 0 {
			if e := tx.Create(&p.Members).Error; e != nil {
				return e
			}
		}
		if e := b.save(tx, "sharing", "", ""); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.share", fmt.Sprintf("#%d · v%d · %d 条", b.ID, b.Revision, len(p.Members)))
	})
	return b, e
}
func (a *App) wikiEmployee(tx *gorm.DB, u core.Actor, emp assistant, b wikiBook) bool {
	for _, id := range emp.skillIDs() {
		cfg, who, e := a.resolveEmployee(tx, u, emp.ID, id)
		if e != nil || cfg.Skill.Kind != "knowledge" || cfg.Agent.Bindings.Scope == "remote" || cfg.Agent.Bindings.Scope == "off" {
			continue
		}
		if _, e := briefDocuments(tx, who, b.Materials, true, false); e == nil {
			return true
		}
	}
	return false
}

type teamWiki struct {
	ID       int64      `json:"id"`
	Title    string     `json:"title"`
	Revision int64      `json:"revision"`
	Rights   wikiRights `json:"rights"`
	Owner    bool       `json:"owner"`
}

func (a *App) wikiAccess(tx *gorm.DB, u core.Actor, b wikiBook, agentID int64) (teamWiki, error) {
	res := teamWiki{ID: b.ID, Title: b.Title, Revision: b.Revision, Owner: b.OwnerID == u.ID}
	if !u.Can("ai:library:collaborate") || !u.Can("ai:library:curate") {
		return res, core.Denied
	}
	for _, action := range []string{"knowledge:document:search", "ai:library:curate", "ai:library:collaborate"} {
		if _, err := briefDocuments(tx, u.WithAction(action), b.Materials, true, false); err != nil {
			return res, err
		}
	}
	if res.Owner && agentID == 0 {
		res.Rights = wikiRights{categories, categories, categories}
		return res, nil
	}
	owner, e := flowUser(tx, b.OwnerID, 0)
	if e != nil || !owner.Can("ai:library:share") {
		return res, core.Denied
	}
	if _, err := briefDocuments(tx, owner.WithAction("ai:library:share"), b.Materials, true, false); err != nil {
		return res, err
	}
	var grants []wikiGrant
	if e := tx.Where("book_id=? AND owner_revision=? AND materials_hash=? AND (subject_id=? OR department=?) AND agent_id=?", b.ID, owner.Revision, b.materialsKey(), u.ID, u.Dept, agentID).Find(&grants).Error; e != nil {
		return res, e
	}
	var emp assistant
	if agentID > 0 {
		if tx.Where("active").First(&emp, agentID).Error != nil || !a.wikiEmployee(tx, u, emp, b) || !a.wikiEmployee(tx, owner, emp, b) {
			return res, core.Denied
		}
	}
	for _, g := range grants {
		if g.AgentRevision == emp.Revision {
			res.Rights.union(g.Rights)
		}
	}
	if len(res.Rights.Read) == 0 {
		return res, core.Denied
	}
	return res, nil
}
func wikiAgent(r *request) (int64, error) {
	s := r.Query("agentId")
	if s == "" {
		return 0, nil
	}
	id, e := strconv.ParseInt(s, 10, 64)
	if e != nil || id < 0 {
		return 0, core.Bad("无效的员工编号")
	}
	return id, nil
}
func (a *App) sharedList(r *request) (any, error) {
	id, e := wikiAgent(r)
	if e != nil {
		return nil, e
	}
	var books []wikiBook
	q := r.DB.Model(&wikiGrant{}).Select("book_id").Where("agent_id=? AND (subject_id=? OR department=?)", id, r.Actor.ID, r.Actor.Dept)
	if e := r.DB.Where("(owner_id=? AND ?=0) OR id IN (?)", r.Actor.ID, id, q).Order("updated_at DESC").Limit(100).Find(&books).Error; e != nil {
		return nil, e
	}
	items := []teamWiki{}
	for _, b := range books {
		if v, e := a.wikiAccess(r.DB, r.Actor, b, id); e == nil {
			items = append(items, v)
		} else if !businessFailure(e) {
			return nil, e
		}
	}
	return items, store.Fresh(r.DB, r.Actor)
}
func (a *App) sharedRead(r *request) (any, error) {
	id, e := wikiAgent(r)
	if e != nil {
		return nil, e
	}
	var b wikiBook
	if e := r.DB.First(&b, r.ID()).Error; e != nil {
		return nil, e
	}
	v, e := a.wikiAccess(r.DB, r.Actor, b, id)
	if e != nil {
		return nil, e
	}
	var articles []wikiArticle
	if e := r.DB.Where("book_id=? AND NOT private_page AND NOT archived AND category IN ? AND materials_hash=?", b.ID, v.Rights.Read, b.materialsKey()).Order("updated_at DESC").Limit(150).Find(&articles).Error; e != nil {
		return nil, e
	}
	docs, e := briefDocuments(r.DB, r.Actor, b.Materials, true, true)
	if e != nil {
		return nil, e
	}
	pages := []wiki.Page{}
	for _, p := range wiki.Build(docs, b.Focus, nil).Pages {
		category := p.Kind
		if category == "template" {
			category = p.Key
		}
		if !slices.Contains(v.Rights.Read, category) {
			continue
		}
		p.Incoming = nil
		p.Links = nil
		p.Broken = nil
		p.Note = ""
		pages = append(pages, p)
	}
	var current wikiBook
	if e := r.DB.Where("revision=?", b.Revision).First(&current, b.ID).Error; e != nil {
		return nil, core.Conflict
	}
	if _, e := a.wikiAccess(r.DB, r.Actor, current, id); e != nil {
		return nil, e
	}
	if articles == nil {
		articles = []wikiArticle{}
	}
	if e := r.Audit(r.DB, "wiki.shared.read", fmt.Sprintf("#%d · 员工 #%d", b.ID, id)); e != nil {
		return nil, e
	}
	return obj{"book": v, "pages": pages, "articles": articles}, store.Fresh(r.DB, r.Actor)
}
func (a *App) sharedEdit(r *request) (any, error) {
	id, e := wikiAgent(r)
	if e != nil {
		return nil, e
	}
	var p struct {
		Revision  int64  `json:"revision"`
		ArticleID int64  `json:"articleId"`
		Version   int64  `json:"version"`
		Category  string `json:"category"`
		Title     string `json:"title"`
		Body      string `json:"body"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	remove := r.Request.Method == "DELETE"
	var article wikiArticle
	e = r.manage(func(tx *gorm.DB) error {
		var b wikiBook
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&b, r.ID()).Error; e != nil {
			return e
		}
		v, e := a.wikiAccess(tx, r.Actor, b, id)
		if e != nil {
			return e
		}
		if v.Revision != p.Revision {
			return core.Conflict
		}
		allowed := v.Rights.Write
		if remove {
			allowed = v.Rights.Delete
		}
		if !slices.Contains(allowed, p.Category) {
			return core.Denied
		}
		if p.ArticleID != 0 {
			if p.ArticleID < 0 || tx.Where("book_id=? AND NOT private_page AND NOT archived AND materials_hash=? AND category=?", b.ID, b.materialsKey(), p.Category).First(&article, p.ArticleID).Error != nil {
				return core.Denied
			}
			if p.Version != article.Revision {
				return core.Conflict
			}
		} else if remove || p.Version != 0 {
			return core.Bad("请选择页面")
		}
		if p.ArticleID > 0 {
			if e := b.flagLinks(tx, article.Title); e != nil {
				return e
			}
		}
		action := "article"
		if remove {
			action = "remove-article"
			if e := tx.Delete(&article).Error; e != nil {
				return e
			}
		} else {
			if !core.Text(p.Title, 90) || strings.TrimSpace(p.Body) == "" || utf8.RuneCountInString(p.Body) > 8000 || strings.ContainsRune(p.Body, 0) {
				return core.Bad("标题不超过 90 字，正文为 1 到 8000 字")
			}
			if p.ArticleID == 0 {
				var n int64
				if e := tx.Model(&wikiArticle{}).Where("book_id=? AND materials_hash=?", b.ID, b.materialsKey()).Count(&n).Error; e != nil {
					return e
				}
				if n >= 150 {
					return core.Bad("每个来源版本最多 150 页共建内容")
				}
			}
			article.Edited = true
			article.Title = p.Title
			article.Body = p.Body
			article.Category = p.Category
			article.AuthorID = r.Actor.ID
			article.AuthorName = r.Actor.Name
			article.BookID = b.ID
			article.MaterialsHash = b.materialsKey()
			article.Revision++
			if e := tx.Save(&article).Error; e != nil {
				return e
			}
		}
		if e := b.save(tx, action, "", ""); e != nil {
			return e
		}
		return r.Audit(tx, "wiki."+action, fmt.Sprintf("#%d · 共享页 #%d · 员工 #%d", b.ID, article.ID, id))
	})
	return obj{"id": article.ID, "version": article.Revision}, e
}
