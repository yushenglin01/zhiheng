package server

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/access"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

const issueCode = "ai:developer:issue"
const hookCode = "ai:developer:hook"

var developerScopes = map[string]string{"ask": "bi:ask:execute", "query": "bi:query:execute", "search": "knowledge:document:search", "agent": "ai:agent:run", "event": "ai:trigger:emit"}
var tokenMethods = map[string]string{
	"POST /api/a2a": "agent", "GET /api/a2a/card": "agent", "GET /.well-known/agent-card.json": "agent",
	"POST /api/ask": "ask", "POST /api/query": "query", "POST /api/search": "search",
	"POST /api/ai/agents/:id/run": "agent", "GET /api/ai/runs/:id": "agent", "POST /api/ai/events": "event",
}
var invalidToken = core.Fail(401, "令牌无效或已过期")

type devToken struct {
	ID           int64      `json:"id"`
	UserID       int64      `json:"-"`
	UserRevision int64      `json:"-"`
	Issuer       string     `json:"-"`
	Name         string     `json:"name"`
	Prefix       string     `json:"prefix"`
	Digest       string     `json:"-"`
	Scopes       []string   `json:"scopes" gorm:"serializer:json;type:jsonb"`
	SourceIDs    []int64    `json:"sourceIds" gorm:"serializer:json;type:jsonb"`
	AgentIDs     []int64    `json:"agentIds" gorm:"serializer:json;type:jsonb"`
	CreatedAt    time.Time  `json:"createdAt"`
	ExpiresAt    time.Time  `json:"expiresAt"`
	RevokedAt    *time.Time `json:"revokedAt"`
	LastUsedAt   *time.Time `json:"lastUsedAt"`
	Status       string     `json:"status" gorm:"-"`
}

func (devToken) TableName() string { return "dev_tokens" }
func (a *App) developerRoutes(api *gin.RouterGroup) {
	g := api.Group("/developer")
	g.GET("", a.wrap("ai:developer:view", a.developer))
	g.POST("/tokens", a.wrap(issueCode, a.issueToken))
	g.DELETE("/tokens/:id", a.wrap("ai:developer:view", a.revokeToken))
	g.POST("/hooks", a.wrap(hookCode, a.subscribe))
	g.GET("/hooks/:id/history", a.wrap("ai:developer:view", a.hookHistory))
	g.POST("/hooks/:id/test", a.wrap(hookCode, a.testHook))
	g.DELETE("/hooks/:id", a.wrap("ai:developer:view", a.unsubscribe))
	g.POST("/deliveries/:id/retry", a.wrap(hookCode, a.retryHook))
}

// A single grant must cover both API issuance and the actual operation.
// Keep Casbin's subject restrictions and the resource-level checks performed
// by each endpoint. Tokens never obtain a dashboard session.
func developerActor(u core.Actor, scope string) (core.Actor, error) {
	action, ok := developerScopes[scope]
	if !ok || !u.Can(issueCode) || !u.Can(action) {
		return u, core.Denied
	}
	grants := []core.Grant{}
	for _, g := range u.Access.Grants {
		if g.Has(issueCode) && g.Has(action) {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 {
		return u, core.Denied
	}
	var e error
	u.Access, e = access.Compile(grants, u.Access.Limits)
	u.Action = action
	return u, e
}
func (t devToken) permits(d AgentRun) bool {
	if !slices.Contains(t.Scopes, "agent") || !slices.Contains(t.AgentIDs, d.AgentID) {
		return false
	}
	switch d.Kind {
	case "data":
		return slices.Contains(t.Scopes, "ask") && slices.Contains(t.SourceIDs, idValue(d.SourceID))
	case "knowledge":
		return slices.Contains(t.Scopes, "search")
	case "chat":
		return true
	}
	return false
}
func (a *App) tokenActor(r *request) (core.Actor, error) {
	var u core.Actor
	if !a.limiter.Take("developer-ip:"+r.ClientIP(), 600, time.Minute) {
		return u, core.Fail(429, "接口调用过于频繁")
	}
	auth := r.Request.Header.Values("Authorization")
	if len(auth) != 1 || r.GetHeader("Cookie") != "" {
		return u, invalidToken
	}
	kind, raw, ok := strings.Cut(auth[0], " ")
	if !ok || !strings.EqualFold(kind, "Bearer") || !strings.HasPrefix(raw, "zhp_") || len(raw) != 68 {
		return u, invalidToken
	}
	var t devToken
	e := r.DB.Where("digest=? AND revoked_at IS NULL AND expires_at>now()", tokenHash(raw)).Take(&t).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return u, invalidToken
	}
	if e != nil {
		return u, e
	}
	u, e = flowUser(r.DB, t.UserID, t.UserRevision)
	if e != nil || t.Issuer != "" && !a.identityValid(r.DB, t.UserID, t.Issuer, t.CreatedAt) {
		return u, invalidToken
	}
	scope := tokenMethods[r.Request.Method+" "+r.FullPath()]
	if scope == "" || !slices.Contains(t.Scopes, scope) || scope == "agent" && r.FullPath() == "/api/ai/agents/:id/run" && !slices.Contains(t.AgentIDs, r.ID()) {
		return u, core.Denied
	}
	u, e = developerActor(u, scope)
	if e != nil {
		return u, e
	}
	if !a.limiter.Take(fmt.Sprintf("pat:%d", t.ID), 120, time.Minute) {
		return u, core.Fail(429, "令牌调用频率超限")
	}
	r.Token = &t
	if e := r.DB.Model(&t).Where("last_used_at IS NULL OR last_used_at<now()-interval '20 seconds'").Update("last_used_at", time.Now()).Error; e != nil {
		return u, e
	}
	return u, nil
}
func (r *request) tokenFresh(db *gorm.DB, lock bool) error {
	if r.Token == nil {
		return nil
	}
	q := db.Select("id").Where("id=? AND user_id=? AND user_revision=? AND revoked_at IS NULL AND expires_at>clock_timestamp()", r.Token.ID, r.Actor.ID, r.Actor.Revision)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	var t devToken
	if e := q.Take(&t).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return invalidToken
		}
		return e
	}
	return store.Fresh(db, r.Actor)
}
func (a *App) authorizeTokenRun(db *gorm.DB, u core.Actor, d AgentRun) (core.Actor, error) {
	var t devToken
	if err := db.Where("id=? AND user_id=? AND user_revision=? AND revoked_at IS NULL AND expires_at>clock_timestamp()", idValue(d.TokenID), u.ID, u.Revision).Take(&t).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return u, core.Denied
		}
		return u, err
	}
	if !t.permits(d) || t.Issuer != "" && !a.identityValid(db, t.UserID, t.Issuer, t.CreatedAt) {
		return u, core.Denied
	}
	return developerActor(u, "agent")
}

type resourceOption struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type developerOptions struct {
	Scopes  []string         `json:"scopes"`
	Sources []resourceOption `json:"sources"`
	Agents  []resourceOption `json:"agents"`
}

func tokenOptions(db *gorm.DB, u core.Actor) (developerOptions, error) {
	v := developerOptions{[]string{}, []resourceOption{}, []resourceOption{}}
	ids := []int64{}
	for _, scope := range []string{"query", "ask", "search", "agent", "event"} {
		who, e := developerActor(u, scope)
		if e != nil {
			continue
		}
		switch scope {
		case "query", "ask":
			_, visible, e := visibleCatalog(db, who)
			if e != nil {
				return v, e
			}
			if len(visible) == 0 {
				continue
			}
			ids = append(ids, visible...)
		case "agent":
			var rows []resourceOption
			if e := db.Model(&assistant{}).Select("id,name").Where("active").Order("id").Scan(&rows).Error; e != nil {
				return v, e
			}
			for _, x := range rows {
				if agentAllowed(who, x.ID, "ai:agent:run") {
					v.Agents = append(v.Agents, x)
				}
			}
			if len(v.Agents) == 0 {
				continue
			}
		}
		v.Scopes = append(v.Scopes, scope)
	}
	if len(ids) > 0 {
		if e := db.Model(&store.Source{}).Select("id,name").Where("id IN ?", ids).Order("id").Scan(&v.Sources).Error; e != nil {
			return v, e
		}
	}
	return v, nil
}
func (a *App) developer(r *request) (any, error) {
	options, e := tokenOptions(r.DB, r.Actor)
	if e != nil {
		return nil, e
	}
	tokens := []devToken{}
	if e := r.DB.Where("user_id=?", r.Actor.ID).Order("(revoked_at is null AND expires_at>now()) DESC,id DESC").Limit(100).Find(&tokens).Error; e != nil {
		return nil, e
	}
	for i, t := range tokens {
		state := "active"
		switch {
		case t.RevokedAt != nil:
			state = "revoked"
		case time.Now().After(t.ExpiresAt):
			state = "expired"
		case t.UserRevision != r.Actor.Revision || !r.Actor.Can(issueCode) || t.Issuer != "" && !a.identityValid(r.DB, t.UserID, t.Issuer, t.CreatedAt):
			state = "invalid"
		}
		tokens[i].Status = state
	}
	hooks, e := a.listHooks(r)
	if e != nil {
		return nil, e
	}
	return obj{"tokens": tokens, "options": options, "hooks": hooks, "spaceId": a.spaceID, "docs": a.Cfg.Services.OpenAPI.Enabled && r.Actor.Can("ai:developer:docs")}, nil
}
func permittedIDs(ids []int64, choices []resourceOption) bool {
	for i, id := range ids {
		if id < 1 || slices.Contains(ids[:i], id) || !slices.ContainsFunc(choices, func(o resourceOption) bool { return o.ID == id }) {
			return false
		}
	}
	return true
}
func (a *App) issueToken(r *request) (any, error) {
	var p struct {
		Name      string   `json:"name"`
		Days      int      `json:"days"`
		Scopes    []string `json:"scopes"`
		SourceIDs []int64  `json:"sourceIds"`
		AgentIDs  []int64  `json:"agentIds"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Name, 48) || p.Days < 1 || p.Days > 90 || len(p.Scopes) == 0 || len(p.Scopes) > len(developerScopes) || len(p.SourceIDs) > 64 || len(p.AgentIDs) > 64 {
		return nil, core.Bad("请填写名称、用途和 1 至 90 天有效期")
	}
	if slices.Contains(p.Scopes, "agent") != (len(p.AgentIDs) > 0) || (slices.Contains(p.Scopes, "ask") || slices.Contains(p.Scopes, "query")) != (len(p.SourceIDs) > 0) {
		return nil, core.Bad("请为所选用途明确指定员工或数据源")
	}
	raw := "zhp_" + config.Random(32)
	t := devToken{Name: p.Name, Prefix: raw[:12], Digest: tokenHash(raw), Issuer: r.Actor.Issuer, UserID: r.Actor.ID, UserRevision: r.Actor.Revision, Scopes: p.Scopes, SourceIDs: append([]int64{}, p.SourceIDs...), AgentIDs: append([]int64{}, p.AgentIDs...), ExpiresAt: time.Now().UTC().Add(time.Hour * 24 * time.Duration(p.Days)), Status: "active"}
	err := r.manage(func(tx *gorm.DB) error {
		var n int64
		if e := tx.Model(&devToken{}).Where("user_id=? AND user_revision=? AND revoked_at IS NULL AND expires_at>now()", r.Actor.ID, r.Actor.Revision).Count(&n).Error; e != nil {
			return e
		}
		if n >= 20 {
			return core.Bad("有效令牌已满 20 个，请撤销不再使用的令牌")
		}
		options, e := tokenOptions(tx, r.Actor)
		if e != nil {
			return e
		}
		for i, s := range p.Scopes {
			if slices.Contains(p.Scopes[:i], s) || !slices.Contains(options.Scopes, s) {
				return core.Denied
			}
		}
		if !permittedIDs(p.SourceIDs, options.Sources) || !permittedIDs(p.AgentIDs, options.Agents) {
			return core.Denied
		}
		if e := tx.Create(&t).Error; e != nil {
			return e
		}
		return r.Audit(tx, "developer.issue", fmt.Sprintf("#%d · %s", t.ID, strings.Join(t.Scopes, ",")))
	})
	if err != nil {
		return nil, err
	}
	return obj{"token": raw, "item": t}, nil
}
func (a *App) revokeToken(r *request) (any, error) {
	var stopped []int64
	err := r.manage(func(tx *gorm.DB) error {
		res := tx.Model(&devToken{}).Where("id=? AND user_id=? AND revoked_at IS NULL", r.ID(), r.Actor.ID).Update("revoked_at", time.Now())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Missing
		}
		if e := tx.Raw("UPDATE ai_runs SET state='cancelled',detail='个人令牌已撤销',ended_at=now(),updated_at=now() WHERE token_id=? AND state IN ('pending','queued','running') RETURNING id", r.ID()).Scan(&stopped).Error; e != nil {
			return e
		}
		return r.Audit(tx, "developer.revoke", fmt.Sprint(r.ID()))
	})
	if err == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return obj{"ok": true, "stopped": len(stopped)}, err
}
