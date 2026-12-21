package server

import (
	"fmt"
	"strconv"

	"gorm.io/gorm"
	"zhiheng/internal/auth"
	"zhiheng/internal/core"
)

// Decisions require a separate top-level, authenticated confirmation. An
// iframe ticket alone cannot see the queue or decide a request.
func (a *App) reviewerGrant(db *gorm.DB, r *request) (embedGrant, error) {
	var g embedGrant
	cookie, e := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	if r.Token != nil || e != nil || cookie == "" || r.ID() < 1 {
		return g, core.Denied
	}
	if e = db.Where("alias=? AND owner_id=? AND session_digest=? AND reviews AND tools", r.Query("site"), r.Actor.ID, auth.Digest(cookie)).First(&g, r.ID()).Error; e != nil {
		return g, core.Denied
	}
	if _, e = a.embedIdentity(db, r.Actor, g); e != nil {
		return g, e
	}
	return g, nil
}
func (a *App) portalCheck(tx *gorm.DB, g embedGrant, u core.Actor, d AgentRun) error {
	if d.EmbedID == nil || d.Delegation != embedCode || d.Kind != "tool" || d.AgentID != g.AgentID || d.SkillID != g.SkillID || d.UserID == u.ID || d.FlowRunID != nil || d.BoardID != nil {
		return core.Denied
	}
	var owner embedGrant
	if tx.Where("alias=? AND tools AND owner_id=? AND owner_revision=?", g.Alias, d.UserID, d.UserRevision).First(&owner, *d.EmbedID).Error != nil {
		return core.Denied
	}
	requester, e := flowUser(tx, d.UserID, d.UserRevision)
	if e != nil || !u.Admin() && (requester.Dept != u.Dept || requester.Admin()) {
		return core.Denied
	}
	if _, e = a.embedIdentity(tx, requester, owner); e != nil {
		return core.Denied
	}
	cfg, _, e := a.authorizeRun(tx, requester, d)
	if e != nil || cfg.MCP.Extension != nil || !cfg.Agent.RequiresReview {
		return core.Denied
	}
	return nil
}
func (a *App) portalPending(r *request) (any, error) {
	g, e := a.reviewerGrant(r.DB, r)
	if e != nil {
		return nil, e
	}
	var items []AgentRun
	q := r.DB.Where(`kind='tool' AND state='pending' AND delegation=? AND agent_id=? AND skill_id=? AND user_id<>? AND created_at>now()-interval '15 minutes'
  AND embed_id IN(SELECT id FROM embed_grants WHERE alias=? AND tools AND revoked_at IS NULL AND expires_at>now())`, embedCode, g.AgentID, g.SkillID, r.Actor.ID, g.Alias)
	if !r.Actor.Admin() {
		q = q.Where("user_id IN (SELECT id FROM users WHERE active AND dept=? AND role<>'admin')", r.Actor.Dept)
	}
	if e = q.Order("id DESC").Limit(40).Find(&items).Error; e != nil {
		return nil, e
	}
	out := []obj{}
	for _, d := range items {
		if a.portalCheck(r.DB, g, r.Actor, d) != nil {
			continue
		}
		user, e := flowUser(r.DB, d.UserID, d.UserRevision)
		if e != nil {
			continue
		}
		out = append(out, obj{"id": d.ID, "name": user.Name, "login": user.Login, "department": user.Dept, "agent": d.AgentName, "input": d.ExecutionInput, "arguments": d.ToolArguments, "tool": d.ToolName, "createdAt": d.CreatedAt})
	}
	if _, e = a.reviewerGrant(r.DB, r); e != nil {
		return nil, e
	}
	return out, r.Audit(r.DB, "portal.review.list", fmt.Sprint(g.ID))
}
func (a *App) portalDecision(r *request) (any, error) {
	id, e := strconv.ParseInt(r.Param("run"), 10, 64)
	if e != nil || id <= 0 {
		return nil, core.Missing
	}
	if _, e = a.reviewerGrant(r.DB, r); e != nil {
		return nil, e
	}
	return a.reviewSelected(r, id, func(tx *gorm.DB, d AgentRun) error {
		g, e := a.reviewerGrant(tx, r)
		if e != nil {
			return e
		}
		if e = a.portalCheck(tx, g, r.Actor, d); e != nil {
			return e
		}
		return r.Audit(tx, "portal.review", fmt.Sprintf("授权 #%d · 任务 #%d", g.ID, d.ID))
	})
}
