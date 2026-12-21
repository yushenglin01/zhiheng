package server

import (
	"crypto/ed25519"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/sdk/delegation"
)

func assertionKey(s config.MCPService) (ed25519.PrivateKey, error) {
	b, e := base64.StdEncoding.DecodeString(s.DelegationSeed)
	if e != nil || len(b) != ed25519.SeedSize {
		return nil, core.Denied
	}
	return ed25519.NewKeyFromSeed(b), nil
}
func (a *App) mcpSubject(who core.Actor, d AgentRun, c workerConfig, args map[string]any) (delegation.Subject, error) {
	p := c.MCP.Tools[c.Tool.Remote]
	params := obj{}
	for k, v := range args {
		params[k] = v
	}
	params[p.Login] = who.Login
	params[p.Department] = who.Dept
	params[p.Input] = d.ExecutionInput
	hash, e := delegation.Digest(params)
	scope := "self"
	for _, g := range who.Access.Grants {
		if g.Has("ai:tool:execute") && (g.Scope == "all" || g.Scope == "department") {
			scope = "department"
		}
	}
	return delegation.Subject{UserID: who.ID, Revision: who.Revision, Login: who.Login, Department: who.Dept, SpaceID: a.spaceID, Scope: scope, AgentID: d.AgentID, RunID: d.ID, Tool: c.Tool.Remote, Binding: hash}, e
}
func (a *App) delegateTool(db *gorm.DB, u core.Actor, d AgentRun, c workerConfig, args map[string]any) (string, error) {
	if c.MCP.DelegationSeed == "" {
		return "", nil
	}
	priv, e := assertionKey(c.MCP)
	if e != nil {
		return "", e
	}
	s, e := a.mcpSubject(u, d, c, args)
	if e != nil {
		return "", e
	}
	raw, e := delegation.Issue(priv, c.Tool.Service, s, time.Now())
	if e != nil {
		return "", e
	}
	if e := store.Audit(db, u, "mcp.issue", fmt.Sprintf("%s · #%d", c.Tool.Service, d.ID), "success", d.RequestID); e != nil {
		return "", e
	}
	return raw, nil
}
func (a *App) consumeAssertion(r *request) (any, error) {
	alias := r.Param("alias")
	cfg, ok := a.services().MCP[alias]
	if !ok || cfg.DelegationSeed == "" || cfg.Key == "" || r.GetHeader("Cookie") != "" || !a.limiter.Take("mcp-consume:"+r.ClientIP(), 240, time.Minute) {
		return nil, core.Denied
	}
	if subtle.ConstantTimeCompare([]byte(r.GetHeader("Authorization")), []byte("Bearer "+cfg.Key)) != 1 {
		return nil, core.Denied
	}
	var input struct {
		Token string `json:"token"`
	}
	if e := r.BindJSON(&input); e != nil {
		return nil, e
	}
	priv, e := assertionKey(cfg)
	if e != nil {
		return nil, e
	}
	c, e := delegation.Verify(priv.Public().(ed25519.PublicKey), input.Token, alias, a.spaceID, time.Now())
	deny := func() (any, error) {
		if e := store.Audit(r.DB, core.Actor{Name: "内网工具"}, "mcp.refuse", alias, "denied", r.RID); e != nil {
			return nil, e
		}
		return nil, core.Denied
	}
	if e != nil {
		return deny()
	}
	e = r.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338111)").Error; e != nil {
			return e
		}
		var d AgentRun
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("kind='tool' AND state='running' AND user_id=?", c.UserID).First(&d, c.RunID).Error; e != nil || d.ReviewBy == nil || *d.ReviewBy == d.UserID {
			return core.Denied
		}
		user, e := flowUser(tx, d.UserID, d.UserRevision)
		if e != nil {
			return core.Denied
		}
		v, u, e := a.authorizeRun(tx, user, d)
		if e != nil || v.Tool.Service != alias || !v.Agent.RequiresReview {
			return core.Denied
		}
		reviewer, e := flowUser(tx, *d.ReviewBy, 0)
		if e != nil || !agentAllowed(reviewer, d.AgentID, "ai:review:decide") || !reviewer.Admin() && (reviewer.Dept != user.Dept || user.Admin()) {
			return core.Denied
		}
		args, e := decodeArguments(d, v)
		if e != nil {
			return core.Denied
		}
		expected, e := a.mcpSubject(u, d, v, args)
		if e != nil || expected != c.Subject || !time.Now().Before(c.ExpiresAt.Time) {
			return core.Denied
		}
		res := tx.Exec("INSERT INTO ai_delegation_receipts(run_id,nonce_hash,service) VALUES (?,?,?) ON CONFLICT DO NOTHING", d.ID, tokenHash(c.ID), alias)
		if res.Error != nil || res.RowsAffected != 1 {
			return core.Denied
		}
		return store.Audit(tx, user, "mcp.consume", fmt.Sprintf("%s · #%d", alias, d.ID), "success", r.RID)
	})
	if e != nil {
		return deny()
	}
	return obj{"active": true}, nil
}
