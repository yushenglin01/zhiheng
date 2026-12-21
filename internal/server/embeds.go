package server

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"slices"
	"strings"
	"time"
	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

const embedCode = "ai:embed:connect"

type PortalPermissions struct {
	Attachments bool `json:"attachments"`
	Tools       bool `json:"tools"`
	Reviews     bool `json:"reviews"`
}
type embedGrant struct {
	PortalPermissions `gorm:"embedded"`
	ID                int64      `json:"id"`
	OwnerID           int64      `json:"-"`
	OwnerRevision     int64      `json:"-"`
	Alias             string     `json:"alias"`
	Stamp             string     `json:"-"`
	Digest            string     `json:"-"`
	SessionDigest     string     `json:"-"`
	AgentID           int64      `json:"agentId"`
	SkillID           int64      `json:"skillId"`
	SourceID          *int64     `json:"sourceId,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	ExpiresAt         time.Time  `json:"expiresAt"`
	RevokedAt         *time.Time `json:"revokedAt,omitempty"`
	Active            bool       `json:"active" gorm:"-"`
}

func (embedGrant) TableName() string { return "embed_grants" }
func (a *App) serveEmbed(g *gin.Engine, spa http.Handler) {
	// No general SPA fallback can be embedded, not even the authorization popup.
	g.GET("/embedded-chat/:alias", func(c *gin.Context) {
		alias := c.Param("alias")
		p, ok := a.Cfg.Services.Portals[alias]
		if !ok || c.Request.URL.EscapedPath() != "/embedded-chat/"+alias || c.Request.URL.RawQuery != "" {
			sendError(c, core.Missing, c.GetString("rid"))
			return
		}
		h := c.Writer.Header()
		h.Del("X-Frame-Options")
		h.Set("Content-Security-Policy", strings.Replace(h.Get("Content-Security-Policy"), "frame-ancestors 'none'", "frame-ancestors "+p.Origin, 1))
		spa.ServeHTTP(c.Writer, c.Request)
	})
	g.GET("/api/embedded-chat/:alias", a.wrap("public", func(r *request) (any, error) {
		p, ok := a.Cfg.Services.Portals[r.Param("alias")]
		if !ok {
			return nil, core.Missing
		}
		return obj{"origin": p.Origin, "spaceId": p.SpaceID, "name": p.Name}, nil
	}))
}

func (a *App) embedRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai/embeds")
	g.GET("", a.wrap("ai:embed:view", a.embeds))
	g.GET("/options", a.wrap(embedCode, func(r *request) (any, error) { return a.employeeChoices(r, embedCode) }))
	g.POST("", a.wrap(embedCode, a.issueEmbed))
	g.DELETE("/:id", a.wrap("ai:embed:view", a.deleteEmbed))
	g.GET("/:id/reviews", a.wrap("ai:embed:review", a.portalPending))
	g.POST("/:id/reviews/:run", a.wrap("ai:embed:review", a.portalDecision))
	for _, op := range []string{"send", "read", "close", "check", "file"} {
		api.POST("/embedded-chat/:alias/"+op, a.wrap("public", func(r *request) (any, error) { return a.embedded(r, op) }))
	}
}

type portalOption struct {
	Alias   string `json:"alias"`
	Origin  string `json:"origin"`
	Name    string `json:"name"`
	SpaceID int64  `json:"spaceId"`
}

func (a *App) embeds(r *request) (any, error) {
	apps := []portalOption{}
	for alias, p := range a.Cfg.Services.Portals {
		if p.SpaceID == a.spaceID && p.Allows(r.Actor) && r.Actor.Can(embedCode) {
			apps = append(apps, portalOption{alias, p.Origin, p.Name, p.SpaceID})
		}
	}
	slices.SortFunc(apps, func(x, y portalOption) int { return strings.Compare(x.Alias, y.Alias) })
	items := []embedGrant{}
	if e := r.DB.Where("owner_id=?", r.Actor.ID).Order("id DESC").Limit(60).Find(&items).Error; e != nil {
		return nil, e
	}
	// One check for all recent sessions. No raw session identifier leaves the server.
	var sessions []string
	if len(items) > 0 {
		if e := r.DB.Table("public.sessions").Where("user_id=? AND expires_at>now()", r.Actor.ID).Pluck("id", &sessions).Error; e != nil {
			return nil, e
		}
	}
	for i, g := range items {
		_, e := a.embedScope(r.Actor, g)
		items[i].Active = e == nil && slices.Contains(sessions, g.SessionDigest)
	}
	return obj{"sites": apps, "grants": items}, nil
}

func (a *App) embedScope(u core.Actor, g embedGrant) (core.Actor, error) {
	p, ok := a.Cfg.Services.Portals[g.Alias]
	if !ok || p.SpaceID != a.spaceID || g.OwnerID != u.ID || g.OwnerRevision != u.Revision || !p.Allows(u) || g.RevokedAt != nil || !time.Now().Before(g.ExpiresAt) || tokenHash(core.JSON(p)) != g.Stamp {
		return u, core.Denied
	}
	who, e := delegatedIdentity(u, g.AgentID, embedCode)
	if e != nil {
		return who, e
	}
	if g.Attachments && (!agentAllowed(who, g.AgentID, "ai:embed:files") || !agentAllowed(who, g.AgentID, "ai:agent:attach") || !agentAllowed(who, g.AgentID, "ai:agent:export")) || g.Tools && (!agentAllowed(who, g.AgentID, "ai:embed:tool") || !agentAllowed(who, g.AgentID, "ai:tool:execute")) || g.Reviews && (!g.Tools || !agentAllowed(who, g.AgentID, "ai:embed:review") || !agentAllowed(who, g.AgentID, "ai:review:view") || !agentAllowed(who, g.AgentID, "ai:review:decide")) {
		return who, core.Denied
	}
	return who, nil
}

func (a *App) embedIdentity(db *gorm.DB, u core.Actor, g embedGrant) (core.Actor, error) {
	who, e := a.embedScope(u, g)
	if e != nil {
		return who, e
	}
	var n int64
	q := db.Table("public.sessions s").Joins("JOIN public.users u ON u.id=s.user_id AND u.revision=s.revision AND u.active AND NOT u.must_change").
		Where("s.user_id=? AND s.id=? AND s.expires_at>now()", g.OwnerID, g.SessionDigest)
	if a.spaceID != 0 {
		q = q.Joins("JOIN public.workspace_members m ON m.user_id=u.id AND m.enabled AND m.space_id=?", a.spaceID).Joins("JOIN public.workspaces w ON w.id=m.space_id AND w.enabled")
	}
	if e := q.Count(&n).Error; e != nil {
		return who, e
	}
	if n != 1 {
		return who, core.Denied
	}
	return who, nil
}
func (a *App) currentEmbed(tx *gorm.DB, u core.Actor, d AgentRun) error {
	var g embedGrant
	if d.Delegation != embedCode || tx.Where("owner_id=? AND agent_id=? AND skill_id=?", u.ID, d.AgentID, d.SkillID).First(&g, *d.EmbedID).Error != nil || idValue(g.SourceID) != idValue(d.SourceID) || d.FileCount > 0 && !g.Attachments || d.Kind == "tool" && !g.Tools {
		return core.Denied
	}
	_, e := a.embedIdentity(tx, u, g)
	return e
}

// Both IM and browser delegation grant a single non-tool employee skill and,
// for data questions, an explicitly selected published source.
func (a *App) privateTarget(tx *gorm.DB, who core.Actor, agent, skill int64, source *int64) (workerConfig, error) {
	c, u, e := a.resolveEmployee(tx, who, agent, skill)
	if e != nil {
		return c, e
	}
	switch c.Skill.Kind {
	case "data":
		if source == nil || c.Agent.SourceID != nil && idValue(c.Agent.SourceID) != *source {
			return c, core.Denied
		}
		if _, e := loadActive(tx, *source, u); e != nil {
			return c, e
		}
	case "knowledge", "chat":
		if source != nil {
			return c, core.Bad("当前技能无需指定数据源")
		}
	default:
		return c, core.Denied
	}
	return c, nil
}

func (a *App) issueEmbed(r *request) (any, error) {
	var p struct {
		PortalPermissions
		Alias    string `json:"alias"`
		AgentID  int64  `json:"agentId"`
		SkillID  int64  `json:"skillId"`
		SourceID *int64 `json:"sourceId"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.AgentID < 1 || p.SkillID < 1 || p.SourceID != nil && *p.SourceID < 1 {
		return nil, core.Bad("请选择员工和技能")
	}
	if r.Token != nil {
		return nil, core.Denied
	}
	if !a.limiter.Take("portal:"+r.Actor.Login, 10, time.Minute) {
		return nil, core.Fail(429, "授权过于频繁")
	}
	raw, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	token := "ze_" + config.Random(32)
	g := embedGrant{PortalPermissions: p.PortalPermissions, Alias: p.Alias, Digest: tokenHash(token), SessionDigest: auth.Digest(raw), Stamp: tokenHash(core.JSON(a.Cfg.Services.Portals[p.Alias])), OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, AgentID: p.AgentID, SkillID: p.SkillID, SourceID: p.SourceID, ExpiresAt: time.Now().Add(15 * time.Minute)}
	var c workerConfig
	err := r.manage(func(tx *gorm.DB) error {
		who, e := a.embedIdentity(tx, r.Actor, g)
		if e != nil {
			return e
		}
		if p.Tools {
			c, _, e = a.resolveEmployee(tx, who, p.AgentID, p.SkillID)
			if e != nil {
				return e
			}
			if p.SourceID != nil || !c.Agent.RequiresReview || c.Skill.Kind != "tool" || c.MCP.Extension != nil {
				return core.Denied
			}
		} else if c, e = a.privateTarget(tx, who, p.AgentID, p.SkillID, p.SourceID); e != nil {
			return e
		}
		if p.Attachments && c.Skill.Kind != "chat" {
			return core.Bad("请用普通文本技能收发附件")
		}
		var n int64
		if e := tx.Model(&embedGrant{}).Where("owner_id=? AND revoked_at IS NULL AND expires_at>now()", r.Actor.ID).Count(&n).Error; e != nil {
			return e
		}
		if n >= 12 {
			return core.Fail(409, "同时最多 12 个授权，请先结束旧会话")
		}
		if e := tx.Create(&g).Error; e != nil {
			return e
		}
		return r.Audit(tx, "portal.authorize", fmt.Sprintf("%s · #%d · 员工 #%d", g.Alias, g.ID, g.AgentID))
	})
	if err != nil {
		return nil, err
	}
	out := obj{"token": token, "expiresAt": g.ExpiresAt, "agent": c.Agent.Name, "skill": c.Skill.Name, "kind": c.Skill.Kind, "id": g.ID, "attachments": g.Attachments, "reviews": g.Reviews}
	if g.Tools {
		out["params"] = c.MCP.Tools[c.Tool.Remote].Params
	}
	return out, nil
}
func (a *App) deleteEmbed(r *request) (any, error) {
	return a.revokeEmbed(r, r.Actor, r.ID())
}
func (a *App) revokeEmbed(r *request, u core.Actor, id int64) (any, error) {
	var stopped []int64
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		x := tx.Model(&embedGrant{}).Where("id=? AND owner_id=? AND revoked_at IS NULL", id, u.ID).Update("revoked_at", time.Now())
		if x.Error != nil {
			return x.Error
		}
		if x.RowsAffected != 1 {
			return core.Missing
		}
		if e := tx.Raw(`UPDATE ai_runs SET state='cancelled',ended_at=now(),updated_at=now(),detail='嵌入授权已结束'
 WHERE state IN ('queued','running','pending') AND embed_id=? AND user_id=? RETURNING id`, id, u.ID).Scan(&stopped).Error; e != nil {
			return e
		}
		return store.Audit(tx, u, "portal.close", fmt.Sprint(id), "success", r.RID)
	})
	if e == nil {
		for _, run := range stopped {
			a.abortRun(run)
		}
	}
	return obj{"ok": true}, e
}
func (a *App) activeEmbed(tx *gorm.DB, r *request, digest string, lock bool) (embedGrant, core.Actor, error) {
	var g embedGrant
	var u core.Actor
	q := tx.Where("alias=? AND digest=? AND revoked_at IS NULL AND expires_at>now()", r.Param("alias"), digest)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if e := q.Take(&g).Error; e != nil {
		return g, u, core.Denied
	}
	u, e := flowUser(tx, g.OwnerID, g.OwnerRevision)
	if e != nil {
		return g, u, e
	}
	who, e := a.embedIdentity(tx, u, g)
	return g, who, e
}
