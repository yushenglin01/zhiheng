package server

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/editorial"
	"zhiheng/internal/store"
)

const writeCode = "ai:content:write"

type contentPost struct {
	ID               int64           `json:"id"`
	OwnerID          int64           `json:"ownerId"`
	OwnerRevision    int64           `json:"-"`
	ReviewerID       *int64          `json:"reviewerId,omitempty"`
	ReviewerRevision int64           `json:"-"`
	Dept             string          `json:"department"`
	Revision         int64           `json:"revision"`
	State            string          `json:"state"`
	Audience         string          `json:"audience"`
	Title            string          `json:"title"`
	TitleKey         string          `json:"-"`
	Detail           string          `json:"detail,omitempty"`
	Spec             editorial.Story `json:"-" gorm:"serializer:json;type:jsonb"`
	ScheduledAt      *time.Time      `json:"scheduledAt,omitempty"`
	PublishedAt      *time.Time      `json:"publishedAt,omitempty"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}
type contentVersion struct {
	ID          int64           `json:"-"`
	PostID      int64           `json:"-"`
	ActorID     int64           `json:"actorId"`
	Revision    int64           `json:"revision"`
	Action      string          `json:"action"`
	State       string          `json:"state"`
	Detail      string          `json:"detail,omitempty"`
	Spec        editorial.Story `json:"-" gorm:"serializer:json;type:jsonb"`
	ScheduledAt *time.Time      `json:"scheduledAt,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
}
type contentPreference struct {
	OwnerID   int64                 `json:"-" gorm:"primaryKey;autoIncrement:false"`
	Revision  int64                 `json:"revision"`
	Style     editorial.Preferences `json:"style" gorm:"serializer:json;type:jsonb"`
	UpdatedAt time.Time             `json:"updatedAt"`
}

func (a *App) contentRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai/content")
	for _, x := range []struct {
		method, path, code string
		f                  endpoint
	}{
		{"GET", "", "view", a.posts}, {"GET", "/:id", "view", a.contentDetail}, {"POST", "", "edit", a.savePost}, {"PUT", "/:id", "edit", a.savePost},
		{"POST", "/:id/submit", "submit", a.postAction("submit")}, {"POST", "/:id/approve", "review", a.postAction("approve")}, {"POST", "/:id/reject", "review", a.postAction("reject")},
		{"POST", "/:id/withdraw", "view", a.postAction("withdraw")}, {"POST", "/:id/archive", "edit", a.postAction("archive")}, {"POST", "/:id/restore", "edit", a.postAction("restore")},
		{"POST", "/:id/export", "export", a.exportPost},
		{"GET", "/preferences", "edit", getStyle(false)}, {"PUT", "/preferences", "edit", putStyle(false)}, {"GET", "/policy", "policy", getStyle(true)}, {"PUT", "/policy", "policy", putStyle(true)},
		{"POST", "/images", "edit", a.addIllustration}, {"GET", "/materials", "edit", a.contentMaterials}, {"GET", "/ideas", "edit", a.ideas},
		{"GET", "/templates", "edit", a.contentTemplates}, {"POST", "/templates", "edit", a.contentTemplates}, {"PUT", "/templates/:id", "edit", a.contentTemplates}, {"DELETE", "/templates/:id", "edit", a.contentTemplates},
		{"POST", "/check", "edit", a.checkStory}, {"POST", "/suggest", "edit", a.suggestContent}, {"POST", "/write", "write", a.suggestContent},
		{"GET", "/write/:id", "write", a.writtenContent}, {"GET", "/options", "write", func(r *request) (any, error) { return a.employeeChoices(r, writeCode) }},
	} {
		g.Handle(x.method, x.path, a.wrap("ai:content:"+x.code, x.f))
	}
}

func contentStyle(db *gorm.DB, owner int64) (contentPreference, error) {
	var v contentPreference
	err := db.Where("owner_id=?", owner).Take(&v).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return contentPreference{OwnerID: owner, Style: editorial.Preferences{Topics: []string{}, Avoid: []string{}}}, nil
	}
	return v, err
}
func getStyle(policy bool) endpoint {
	return func(r *request) (any, error) {
		id := r.Actor.ID
		if policy {
			id = 0
		}
		return contentStyle(r.DB, id)
	}
}
func putStyle(policy bool) endpoint {
	return func(r *request) (any, error) {
		var p struct {
			Revision int64                 `json:"revision"`
			Style    editorial.Preferences `json:"style"`
		}
		if e := r.BindJSON(&p); e != nil {
			return nil, e
		}
		if !p.Style.Valid() || policy && (p.Style.Voice != "" || p.Style.Reader != "" || len(p.Style.Topics) > 0) {
			return nil, core.Bad("请检查写作偏好和禁用词，移除重复或过长的词条")
		}
		if p.Style.Avoid == nil {
			p.Style.Avoid = []string{}
		}
		if p.Style.Topics == nil {
			p.Style.Topics = []string{}
		}
		v := contentPreference{OwnerID: r.Actor.ID, Revision: p.Revision + 1, Style: p.Style}
		action := "content.preference"
		if policy {
			v.OwnerID = 0
			action = "content.policy"
		}
		err := r.manage(func(tx *gorm.DB) error {
			prev, e := contentStyle(tx, v.OwnerID)
			if e != nil {
				return e
			}
			if prev.Revision != p.Revision {
				return core.Conflict
			}
			if p.Revision == 0 {
				e = tx.Create(&v).Error
			} else {
				e = tx.Model(&v).Where("owner_id=?", v.OwnerID).Select("Revision", "Style", "UpdatedAt").Updates(&v).Error
			}
			if e != nil {
				return e
			}
			return r.Audit(tx, action, fmt.Sprint(v.Revision))
		})
		return v, err
	}
}
func (p contentPost) owner(u core.Actor) bool { return u.ID == p.OwnerID && u.Dept == p.Dept }
func (p contentPost) editable() bool {
	return slices.Contains([]string{"draft", "rejected", "withdrawn", "blocked"}, p.State)
}
func (p contentPost) mayReview(u core.Actor) bool {
	return p.OwnerID != u.ID && u.Can("ai:content:review") && (p.Dept == u.Dept || u.Admin()) && (p.Audience != "workspace" || u.Can("ai:content:workspace"))
}
func (p contentPost) visible(u core.Actor) bool {
	return p.owner(u) || p.State == "published" && (p.Dept == u.Dept || u.Admin() || p.Audience == "workspace") || (p.State == "pending" || p.State == "scheduled") && p.mayReview(u)
}
func (p *contentPost) record(tx *gorm.DB, u core.Actor, action, rid string) error {
	p.Revision++
	p.Title = p.Spec.Title
	p.TitleKey = editorial.Key(p.Title)
	p.Audience = p.Spec.Audience
	if e := tx.Save(p).Error; e != nil {
		return e
	}
	v := contentVersion{PostID: p.ID, Revision: p.Revision, ActorID: u.ID, Action: action, State: p.State, Detail: p.Detail, Spec: p.Spec, ScheduledAt: p.ScheduledAt}
	if e := tx.Create(&v).Error; e != nil {
		return e
	}
	for _, im := range p.Spec.Images {
		if e := tx.Exec("INSERT INTO content_illustrations(version_id,image_id) VALUES(?,?)", v.ID, im.ID).Error; e != nil {
			return e
		}
	}
	return store.Audit(tx, u, "content."+action, fmt.Sprintf("稿件 #%d · 版本 %d · %s", p.ID, p.Revision, p.State), "success", rid)
}
func contentDocs(db *gorm.DB, u core.Actor, refs []editorial.Citation, strict bool) ([]store.Document, error) {
	if len(refs) == 0 {
		return []store.Document{}, nil
	}
	u.Action = "knowledge:document:view"
	if !u.Can(u.Action) {
		return nil, core.Denied
	}
	list := make([]reference, len(refs))
	for i, ref := range refs {
		list[i] = reference{ref.ID, ref.Revision}
	}
	return briefDocuments(db, u, list, strict, true)
}
func readContent(tx *gorm.DB, id, revision int64, lock bool) (contentPost, error) {
	var p contentPost
	q := tx
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.First(&p, id).Error; e != nil {
		return p, e
	}
	if lock && (revision < 1 || p.Revision != revision) {
		return p, core.Conflict
	}
	return p, nil
}
func (a *App) savePost(r *request) (any, error) {
	var in struct {
		Spec     editorial.Story `json:"spec"`
		Revision int64           `json:"revision"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if e := in.Spec.Clean(); e != nil {
		return nil, e
	}
	if in.Spec.Audience == "workspace" && !r.Actor.Can("ai:content:workspace") {
		return nil, core.Denied
	}
	p := contentPost{OwnerID: r.Actor.ID, Dept: r.Actor.Dept}
	err := r.manage(func(tx *gorm.DB) error {
		if r.Request.Method == "PUT" {
			var e error
			if p, e = readContent(tx, r.ID(), in.Revision, true); e != nil {
				return e
			}
			if !p.owner(r.Actor) {
				return core.Missing
			}
			if !p.editable() {
				return core.Conflict
			}
		} else if in.Revision != 0 {
			return core.Conflict
		}
		if _, e := contentDocs(tx, r.Actor, in.Spec.Sources, true); e != nil {
			return e
		}
		if _, e := postImages(tx, r.Actor.ID, in.Spec, false); e != nil {
			return e
		}
		p.Spec = in.Spec
		p.OwnerRevision = r.Actor.Revision
		p.reset()
		return p.record(tx, r.Actor, "save", r.RID)
	})
	return p, err
}
func (p *contentPost) reset() {
	p.ReviewerID = nil
	p.ReviewerRevision = 0
	p.ScheduledAt = nil
	p.PublishedAt = nil
	p.Detail = ""
	p.State = "draft"
}
func (a *App) posts(r *request) (any, error) {
	tab := r.Query("view")
	u := r.Actor
	q := r.DB.Model(&contentPost{})
	switch tab {
	case "mine", "archive":
		q = q.Where("owner_id=? AND dept=?", u.ID, u.Dept)
		if tab == "mine" {
			q = q.Where("state<>'archived'")
		} else {
			q = q.Where("state='archived'")
		}
	case "review":
		if !u.Can("ai:content:review") {
			return nil, core.Denied
		}
		q = q.Where("owner_id<>? AND state IN ('pending','scheduled')", u.ID)
		if !u.Admin() {
			q = q.Where("dept=?", u.Dept)
		}
		if !u.Can("ai:content:workspace") {
			q = q.Where("audience='department'")
		}
	case "published":
		q = q.Where("state='published'")
		if !u.Admin() {
			q = q.Where("audience='workspace' OR dept=?", u.Dept)
		}
	case "calendar":
		month, e := time.ParseInLocation("2006-01", r.Query("month"), time.FixedZone("CST", 8*3600))
		if e != nil || month.Year() < 2000 || month.Year() > 2199 {
			return nil, core.Bad("请选择有效月份")
		}
		q = q.Where("state IN ('pending','scheduled','published') AND coalesce(published_at,scheduled_at,updated_at)>=? AND coalesce(published_at,scheduled_at,updated_at)<?", month, month.AddDate(0, 1, 0))
		q = q.Where("(owner_id=? AND dept=?) OR (state='published' AND (dept=? OR audience='workspace' OR ?)) OR (? AND (dept=? OR ?) AND (audience='department' OR ?))", u.ID, u.Dept, u.Dept, u.Admin(), u.Can("ai:content:review"), u.Dept, u.Admin(), u.Can("ai:content:workspace"))
	default:
		return nil, core.Bad("请选择稿件分类")
	}
	if v := strings.TrimSpace(r.Query("q")); v != "" {
		if !core.Text(v, 80) {
			return nil, core.Bad("标题检索词过长")
		}
		q = q.Where("strpos(lower(title),lower(?))>0", v)
	}
	if v := r.Query("before"); v != "" {
		n, e := strconv.ParseInt(v, 10, 64)
		if e != nil || n <= 0 {
			return nil, core.Bad("分页编号错误")
		}
		q = q.Where("id<?", n)
	}
	rows := []contentPost{}
	if e := q.Order("id DESC").Limit(61).Find(&rows).Error; e != nil {
		return nil, e
	}
	ids := map[int64]int64{}
	keys := []int64{}
	for _, p := range rows {
		for _, ref := range p.Spec.Sources {
			if _, ok := ids[ref.ID]; !ok {
				ids[ref.ID] = 0
				keys = append(keys, ref.ID)
			}
		}
	}
	if len(keys) > 0 && u.Can("knowledge:document:view") {
		who := u
		who.Action = "knowledge:document:view"
		var docs []store.Document
		if e := visibleDocs(r.DB, who).Select("id,revision").Where("id IN ?", keys).Find(&docs).Error; e != nil {
			return nil, e
		}
		for _, d := range docs {
			ids[d.ID] = d.Revision
		}
	}
	var before int64
	if len(rows) > 60 {
		before = rows[59].ID
		rows = rows[:60]
	}
	out := []obj{}
	for _, p := range rows {
		if !p.visible(u) {
			continue
		}
		stale, hidden := false, false
		for _, d := range p.Spec.Sources {
			if ids[d.ID] == 0 {
				hidden = true
			}
			if ids[d.ID] != d.Revision {
				stale = true
			}
		}
		if hidden || stale && !p.owner(u) {
			continue
		}
		if !p.owner(u) && p.State == "published" {
			p.Detail = ""
		}
		out = append(out, obj{"post": p, "layout": p.Spec.Layout, "theme": p.Spec.Theme, "stale": stale, "illustrated": len(p.Spec.Images) > 0, "own": p.owner(u), "review": p.mayReview(u)})
	}
	return obj{"items": out, "before": before}, nil
}
