package server

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"strconv"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/wiki"
)

const labPermission = "ai:library:process"
const keyPermission = "ai:library:key"

type wikiRecipe struct {
	BookID        int64       `json:"-" gorm:"primaryKey;autoIncrement:false"`
	OwnerRevision int64       `json:"-"`
	Revision      int64       `json:"revision"`
	Stamp         string      `json:"-"`
	Recipe        wiki.Recipe `json:"recipe" gorm:"serializer:json"`
	LastKey       string      `json:"-"`
	NextAt        *time.Time  `json:"nextAt"`
	UpdatedAt     time.Time   `json:"updatedAt"`
}
type wikiCache struct {
	BookID    int64 `gorm:"primaryKey;autoIncrement:false"`
	Signature string
	Snapshot  wiki.Snapshot `gorm:"serializer:json"`
	UpdatedAt time.Time
}
type wikiJob struct {
	ID             int64       `json:"id"`
	BookID         int64       `json:"bookId"`
	KeyID          int64       `json:"-"`
	OwnerRevision  int64       `json:"-"`
	RecipeRevision int64       `json:"recipeRevision"`
	Signature      string      `json:"-"`
	Kind           string      `json:"kind"`
	Origin         string      `json:"origin"`
	Question       string      `json:"question,omitempty"`
	State          string      `json:"state"`
	Phase          string      `json:"phase"`
	Progress       int         `json:"progress"`
	Result         *wiki.Draft `json:"result,omitempty" gorm:"serializer:json"`
	Events         []string    `json:"events" gorm:"serializer:json"`
	CreatedAt      time.Time   `json:"createdAt"`
	UpdatedAt      time.Time   `json:"updatedAt"`
}

func (a *App) labRoutes(g, api *gin.RouterGroup) {
	x := g.Group("/:id/studio")
	x.GET("", a.wrap(labPermission, a.labRead))
	x.PUT("", a.wrap(labPermission, a.labConfigure))
	x.POST("/jobs", a.wrap(labPermission, a.labEnqueue))
	x.GET("/jobs/:job", a.wrap(labPermission, a.labJobRead))
	x.POST("/pages", a.wrap(labPermission, a.maintainPages))
	x.POST("/keys", a.wrap(keyPermission, a.labKeys))
	for _, path := range []string{"search", "graph", "source", "changes", "research/:job"} {
		api.GET("/library/v1/:id/"+path, a.wrap("public", a.libraryOpen))
	}
	api.POST("/library/v1/:id/research", a.wrap("public", a.libraryOpen))
}
func (b wikiBook) sourceSet() string {
	ids := []int64{}
	for _, v := range b.Materials {
		ids = append(ids, v.ID)
	}
	slices.Sort(ids)
	return tokenHash(core.JSON(ids))
}
func (b wikiBook) signature(p wikiRecipe) string {
	return tokenHash(core.JSON([]any{b.Materials, b.Focus, p.Revision}))
}
func (b wikiBook) labSettings(db *gorm.DB) (wikiRecipe, error) {
	var p wikiRecipe
	if e := db.Where("book_id=?", b.ID).Limit(1).Find(&p).Error; e != nil {
		return p, e
	}
	if p.BookID == 0 {
		p = wikiRecipe{BookID: b.ID, Recipe: wiki.Recipe{Templates: []wiki.Template{{Name: "专题摘要", Scope: "collection", Prompt: b.Focus, Category: "overview"}}, Entities: []wiki.Dictionary{}, Hour: 3}}
	}
	return p, nil
}
func (b wikiBook) pages(tx *gorm.DB) ([]wikiArticle, error) {
	rows := []wikiArticle{}
	e := tx.Where("book_id=? AND materials_hash=?", b.ID, b.materialsKey()).Order("id").Find(&rows).Error
	return rows, e
}
func (b wikiBook) labAccess(db *gorm.DB, u core.Actor, body bool) ([]store.Document, error) {
	if b.OwnerID != u.ID || !u.Can(labPermission) || !u.Can("ai:library:curate") || !u.Can("knowledge:document:search") {
		return nil, core.Denied
	}
	if _, e := briefDocuments(db, u.WithAction(labPermission), b.Materials, true, false); e != nil {
		return nil, e
	}
	return briefDocuments(db, u.WithAction("knowledge:document:search"), b.Materials, true, body)
}
func (a *App) labBinding(db *gorm.DB, u core.Actor, b wikiBook, p wiki.Recipe) (workerConfig, core.Actor, string, error) {
	base := b.sourceSet()
	if p.AgentID == 0 {
		return workerConfig{}, u, base, nil
	}
	scoped, e := delegatedIdentity(u, p.AgentID, labPermission)
	if e != nil {
		return workerConfig{}, u, "", e
	}
	c, who, e := a.resolveEmployee(db, scoped, p.AgentID, p.SkillID)
	if e != nil || c.Agent.RequiresReview || c.Skill.Kind != "chat" || !extractAllowed(c.Services) {
		return c, u, "", core.Denied
	}
	if _, e = b.labAccess(db, who, false); e != nil {
		return c, u, "", e
	}
	return c, who, tokenHash(core.JSON([]any{base, c.providerStamp(), c.Agent.Revision, c.Skill.Revision, c.Model.Revision})), nil
}
func (a *App) labRead(r *request) (any, error) {
	var b wikiBook
	if e := r.DB.Where("owner_id=?", r.Actor.ID).First(&b, r.ID()).Error; e != nil {
		return nil, e
	}
	if _, e := b.labAccess(r.DB, r.Actor, false); e != nil {
		return nil, e
	}
	p, e := b.labSettings(r.DB)
	if e != nil {
		return nil, e
	}
	articles, e := b.pages(r.DB)
	if e != nil {
		return nil, e
	}
	if !r.Actor.Can("ai:library:collaborate") {
		articles = slices.DeleteFunc(articles, func(v wikiArticle) bool { return !v.PrivatePage })
	}
	var stale int64
	if e := r.DB.Model(&wikiArticle{}).Where("book_id=? AND materials_hash<>? AND needs_review AND NOT archived", b.ID, b.materialsKey()).Count(&stale).Error; e != nil {
		return nil, e
	}
	jobs := []wikiJob{}
	if e := r.DB.Where("book_id=?", b.ID).Order("id DESC").Limit(40).Find(&jobs).Error; e != nil {
		return nil, e
	}
	for i, j := range jobs {
		if j.Signature != b.signature(p) {
			jobs[i].Result = nil
			jobs[i].Question = ""
			jobs[i].Phase = "来源或配置已变更，历史正文不可见"
		}
	}
	var cache wikiCache
	if e := r.DB.Where("book_id=? AND signature=?", b.ID, b.signature(p)).Limit(1).Find(&cache).Error; e != nil {
		return nil, e
	}
	entities := []wiki.Entity{}
	index := map[string]int{}
	for _, c := range cache.Snapshot.Chunks {
		for _, item := range c.Entities {
			if k, ok := index[item.Name]; ok {
				for _, alias := range item.Mentions {
					if !slices.Contains(entities[k].Mentions, alias) {
						entities[k].Mentions = append(entities[k].Mentions, alias)
					}
				}
			} else if len(entities) < 300 {
				index[item.Name] = len(entities)
				entities = append(entities, item)
			}
		}
	}
	links := []string{}
	titles := map[string]int{}
	for _, v := range articles {
		if !v.Archived {
			titles[v.Title]++
		}
	}
	for _, v := range cache.Snapshot.Graph.Pages {
		titles[v.Title]++
	}
	for _, v := range articles {
		if !v.Archived {
			for _, k := range wiki.Links(v.Body) {
				if titles[k] == 0 && !slices.Contains(links, k) {
					links = append(links, k)
				}
			}
		}
	}
	choices := []obj{}
	if r.Actor.Can("ai:agent:run") {
		var agents []assistant
		if e := r.DB.Where("active AND NOT requires_review").Order("id").Limit(150).Find(&agents).Error; e != nil {
			return nil, e
		}
		for _, v := range agents {
			for _, id := range v.skillIDs() {
				c, _, _, e := a.labBinding(r.DB, r.Actor, b, wiki.Recipe{AgentID: v.ID, SkillID: id})
				if e == nil {
					choices = append(choices, obj{"id": v.ID, "skillId": id, "name": v.Name + " / " + c.Skill.Name})
				}
			}
		}
	}
	keys := []wikiKey{}
	if r.Actor.Can(keyPermission) {
		if e := r.DB.Where("book_id=?", b.ID).Order("id DESC").Limit(40).Find(&keys).Error; e != nil {
			return nil, e
		}
	}
	if e = b.revalidate(r.DB, r.Actor); e != nil {
		return nil, e
	}
	enabled, e := rolloutFor(r.DB, wikiJobs, r.Actor.ID, b.ID)
	if e != nil {
		return nil, e
	}
	return obj{"jobsEnabled": enabled, "book": b, "plan": p, "choices": choices, "articles": articles, "stale": stale, "jobs": jobs, "chunks": len(cache.Snapshot.Chunks), "reused": cache.Snapshot.Reused, "entities": entities, "broken": links, "keys": keys, "graph": cache.Snapshot.Graph, "cacheAt": cache.UpdatedAt}, r.Audit(r.DB, "wiki.studio.read", fmt.Sprint(b.ID))
}
func (b wikiBook) revalidate(db *gorm.DB, u core.Actor) error {
	var n int64
	if e := db.Model(&wikiBook{}).Where("id=? AND revision=?", b.ID, b.Revision).Count(&n).Error; e != nil {
		return e
	}
	if n != 1 {
		return core.Conflict
	}
	if _, e := b.labAccess(db, u, false); e != nil {
		return e
	}
	return store.Fresh(db, u)
}
func (p *wikiRecipe) schedule(now time.Time) {
	p.NextAt = nil
	if p.Recipe.Daily {
		next := startDay(now).Add(time.Duration(p.Recipe.Hour) * time.Hour)
		if !next.After(now) {
			next = next.AddDate(0, 0, 1)
		}
		p.NextAt = &next
	}
}
func (a *App) labConfigure(r *request) (any, error) {
	var in struct {
		Revision int64       `json:"revision"`
		Recipe   wiki.Recipe `json:"recipe"`
		Consent  bool        `json:"consent"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if e := in.Recipe.Validate(categories); e != nil {
		return nil, e
	}
	if in.Recipe.AgentID != 0 && !in.Consent {
		return nil, core.Bad("请确认仅将当前资料提交给获准的内网模型")
	}
	var b wikiBook
	e := r.manage(func(tx *gorm.DB) error {
		if e := b.get(tx, r, in.Revision); e != nil {
			return e
		}
		if _, e := b.labAccess(tx, r.Actor, false); e != nil {
			return e
		}
		if in.Recipe.Daily || in.Recipe.Auto {
			if e := requireFeature(tx, wikiJobs, r.Actor.ID, b.ID); e != nil {
				return e
			}
		}
		_, _, stamp, e := a.labBinding(tx, r.Actor, b, in.Recipe)
		if e != nil {
			return e
		}
		p, e := b.labSettings(tx)
		if e != nil {
			return e
		}
		p.Revision++
		p.Recipe = in.Recipe
		p.Stamp = stamp
		p.OwnerRevision = r.Actor.Revision
		p.LastKey = ""
		p.schedule(time.Now())
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&p).Error; e != nil {
			return e
		}
		if e = b.save(tx, "recipe", "", ""); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.studio.configure", fmt.Sprintf("#%d v%d", b.ID, p.Revision))
	})
	return b, e
}
func (a *App) labEnqueue(r *request) (any, error) {
	var in struct {
		Revision int64  `json:"revision"`
		Kind     string `json:"kind"`
		Question string `json:"question"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	return a.queueLibrary(r, in.Revision, in.Kind, in.Question, 0)
}
func (a *App) queueLibrary(r *request, rev int64, kind, q string, keyID int64) (any, error) {
	if !slices.Contains([]string{"rebuild", "overview", "process", "research"}, kind) || kind == "research" && !core.Text(q, 500) || kind != "research" && q != "" {
		return nil, core.Bad("请选择加工方式或填写研究问题")
	}
	if !a.limiter.Take("wiki-job:"+r.Actor.Login, 18, time.Minute) {
		return nil, core.Fail(429, "加工过于频繁")
	}
	var job wikiJob
	e := r.manage(func(tx *gorm.DB) error {
		var b wikiBook
		if e := b.get(tx, r, rev); e != nil {
			return e
		}
		if _, e := b.labAccess(tx, r.Actor, false); e != nil {
			return e
		}
		p, e := b.labSettings(tx)
		if e != nil {
			return e
		}
		if keyID != 0 {
			if e = a.checkLibraryKey(tx, b, r.Actor, keyID, "research"); e != nil {
				return e
			}
		}
		origin := "manual"
		if keyID != 0 {
			origin = "api"
		}
		if e = job.enqueue(tx, b, r.Actor, p, kind, q, origin, keyID); e != nil {
			return e
		}
		return r.Audit(tx, "wiki.studio."+kind, fmt.Sprintf("#%d · 任务 #%d", b.ID, job.ID))
	})
	return job, e
}
func (j *wikiJob) enqueue(tx *gorm.DB, b wikiBook, u core.Actor, p wikiRecipe, kind, q, origin string, keyID int64) error {
	if e := requireFeature(tx, wikiJobs, u.ID, b.ID); e != nil {
		return e
	}
	*j = wikiJob{BookID: b.ID, OwnerRevision: u.Revision, RecipeRevision: p.Revision, Signature: b.signature(p), Kind: kind, Origin: origin, Question: q, KeyID: keyID, State: "queued", Phase: "等待处理", Events: []string{"等待处理"}}
	result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(j)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return core.Fail(409, "该专题已有任务在处理")
	}
	return nil
}
func (a *App) labJobRead(r *request) (any, error) { return a.jobFeed(r, 0) }
func (a *App) jobFeed(r *request, key int64) (any, error) {
	id, e := strconv.ParseInt(r.Param("job"), 10, 64)
	if e != nil || id < 1 {
		return nil, core.Missing
	}
	stream := strings.Contains(r.GetHeader("Accept"), "text/event-stream")
	last := ""
	timer := time.NewTimer(22 * time.Second)
	defer timer.Stop()
	tick := time.NewTicker(420 * time.Millisecond)
	defer tick.Stop()
	for {
		var b wikiBook
		if e = r.DB.Where("owner_id=?", r.Actor.ID).First(&b, r.ID()).Error; e != nil {
			return nil, e
		}
		p, e := b.labSettings(r.DB)
		if e != nil {
			return nil, e
		}
		var j wikiJob
		if e = r.DB.Where("book_id=?", b.ID).First(&j, id).Error; e != nil {
			return nil, e
		}
		if key > 0 {
			if key != j.KeyID || j.Kind != "research" {
				return nil, core.Denied
			}
			if e = a.checkLibraryKey(r.DB, b, r.Actor, key, "research"); e != nil {
				return nil, e
			}
		}
		if j.Signature != b.signature(p) || j.OwnerRevision != r.Actor.Revision {
			return nil, core.Conflict
		}
		if e = b.revalidate(r.DB, r.Actor); e != nil {
			return nil, e
		}
		if !stream {
			return j, nil
		}
		if raw := core.JSON(j); last != raw {
			r.Header("Content-Type", "text/event-stream")
			r.Header("X-Accel-Buffering", "no")
			if _, e = fmt.Fprintf(r.Writer, "id: %d\ndata: %s\n\n", len(j.Events), raw); e != nil {
				return nil, e
			}
			r.Writer.Flush()
			last = raw
		}
		if j.State != "queued" && j.State != "running" {
			return nil, nil
		}
		select {
		case <-r.Ctx().Done():
			return nil, nil
		case <-timer.C:
			return nil, nil
		case <-tick.C:
		}
	}
}
