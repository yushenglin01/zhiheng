package server

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
)

type toolApproval struct {
	ID               int64      `json:"id"`
	OriginalID       int64      `json:"originalId"`
	UserID           int64      `json:"userId"`
	UserRevision     int64      `json:"-"`
	UserName         string     `json:"userName"`
	AgentID          int64      `json:"agentId"`
	AgentName        string     `json:"agentName"`
	ToolName         string     `json:"toolName"`
	Scope            string     `json:"scope"`
	ThreadID         *int64     `json:"threadId,omitempty"`
	ReviewerID       int64      `json:"reviewerId"`
	ReviewerRevision int64      `json:"-"`
	ReviewerName     string     `json:"reviewerName"`
	PolicyID         int64      `json:"policyId"`
	Binding          string     `json:"-"`
	Remaining        int        `json:"remaining"`
	CreatedAt        time.Time  `json:"createdAt"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	RevokedBy        *int64     `json:"revokedBy,omitempty"`
}

func (toolApproval) TableName() string { return "ai_tool_approvals" }

type approvalOption struct {
	Scope   string `json:"scope"`
	Count   int    `json:"count"`
	Minutes int    `json:"minutes"`
}

func (a *App) reusable(d AgentRun) bool {
	service, name, ok := strings.Cut(d.ToolName, "/")
	svc := a.services().MCP[service]
	def := svc.Tools[name]
	return ok && def.ReadOnly && def.Reusable && svc.Extension == nil && d.Kind == "tool" && d.ThreadID != nil && d.FlowRunID == nil && d.BoardID == nil && d.TokenID == nil && d.EmbedID == nil && d.Delegation == "" && d.FileCount == 0 && d.MemoryRefs == ""
}
func approvalKey(d AgentRun) string {
	return tokenHash(core.JSON([]any{d.UserID, d.UserRevision, d.AgentID, d.AgentRevision, d.SkillID, d.SkillRevision, d.ModelRevision, d.ToolName, d.ToolRevision, d.ProviderVersion, d.Question, d.ExecutionInput, d.ToolArguments}))
}
func (a *App) issueApproval(tx *gorm.DB, r *request, d AgentRun, who core.Actor, opt approvalOption) error {
	if !a.reusable(d) || !agentAllowed(r.Actor, d.AgentID, "ai:review:grant") {
		return core.Denied
	}
	if !slices.Contains([]string{"thread", "employee"}, opt.Scope) || opt.Count < 1 || opt.Count > 10 || opt.Minutes < 1 || opt.Minutes > 60 {
		return core.Bad("请选择当前会话或指定员工，授权 1 至 10 次，有效期 1 至 60 分钟")
	}
	policy, e := latestGuard(tx)
	if e != nil {
		return e
	}
	g := toolApproval{OriginalID: d.ID, UserID: d.UserID, UserRevision: d.UserRevision, UserName: who.Name, AgentID: d.AgentID, AgentName: d.AgentName, ToolName: d.ToolName, Scope: opt.Scope, ReviewerID: r.Actor.ID, ReviewerRevision: r.Actor.Revision, ReviewerName: r.Actor.Name, PolicyID: policy.ID, Binding: approvalKey(d), Remaining: opt.Count, ExpiresAt: time.Now().Add(time.Duration(opt.Minutes) * time.Minute)}
	if opt.Scope == "thread" {
		g.ThreadID = d.ThreadID
	}
	if e := tx.Create(&g).Error; e != nil {
		return e
	}
	return r.Audit(tx, "ai.grant.issue", fmt.Sprintf("#%d · %s · 申请 #%d", g.ID, g.ToolName, d.ID))
}
func (a *App) validApproval(tx *gorm.DB, g toolApproval, d AgentRun, u core.Actor, version int64) bool {
	if !a.reusable(d) || g.RevokedAt != nil || !time.Now().Before(g.ExpiresAt) || g.UserID != u.ID || g.UserRevision != u.Revision || d.UserID != u.ID || g.AgentID != d.AgentID || g.ReviewerID == u.ID || g.Binding != approvalKey(d) || g.PolicyID != version || g.Scope == "thread" && idValue(g.ThreadID) != idValue(d.ThreadID) {
		return false
	}
	reviewer, e := flowUser(tx, g.ReviewerID, g.ReviewerRevision)
	return e == nil && agentAllowed(reviewer, d.AgentID, "ai:review:decide") && agentAllowed(reviewer, d.AgentID, "ai:review:grant") && (reviewer.Admin() || (!u.Admin() && reviewer.Dept == u.Dept))
}
func (a *App) applyApproval(tx *gorm.DB, r *request, d *AgentRun) error {
	if d.State != "pending" || !a.reusable(*d) {
		return nil
	}
	var grants []toolApproval
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("user_id=? AND agent_id=? AND binding=? AND revoked_at IS NULL AND remaining>0 AND expires_at>now() AND (thread_id IS NULL OR thread_id=?)", d.UserID, d.AgentID, approvalKey(*d), *d.ThreadID).Order("expires_at,id").Find(&grants).Error; e != nil {
		return e
	}
	if len(grants) == 0 {
		return nil
	}
	v, e := latestGuard(tx)
	if e != nil {
		return e
	}
	for _, g := range grants {
		if !a.validApproval(tx, g, *d, r.Actor, v.ID) {
			continue
		}
		res := tx.Model(&g).Where("remaining>0 AND revoked_at IS NULL AND expires_at>now()").Update("remaining", gorm.Expr("remaining-1"))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			continue
		}
		now := time.Now()
		d.State = "queued"
		d.ReuseID = &g.ID
		d.ReviewBy = &g.ReviewerID
		d.ReviewedAt = &now
		d.Reason = fmt.Sprintf("复用授权 #%d，原申请 #%d", g.ID, g.OriginalID)
		return r.Audit(tx, "ai.grant.use", fmt.Sprintf("#%d · %s", g.ID, g.ToolName))
	}
	return nil
}
func (a *App) checkApproval(tx *gorm.DB, d AgentRun, u core.Actor) error {
	if d.ReuseID == nil || !slices.Contains([]string{"queued", "running"}, d.State) {
		return nil
	}
	v, e := latestGuard(tx)
	if e != nil {
		return e
	}
	var g toolApproval
	if e := tx.First(&g, *d.ReuseID).Error; e != nil {
		return e
	}
	if idValue(d.ReviewBy) != g.ReviewerID || !a.validApproval(tx, g, d, u, v.ID) {
		return core.Fail(403, "工具审批授权已失效，请重新提交")
	}
	return nil
}
func (a *App) approvalList(r *request) (any, error) {
	out := []toolApproval{}
	q := r.DB.Order("id DESC").Limit(200)
	if !r.Actor.Admin() {
		q = q.Where("reviewer_id=?", r.Actor.ID)
	}
	if e := q.Find(&out).Error; e != nil {
		return nil, e
	}
	return slices.DeleteFunc(out, func(g toolApproval) bool { return !agentAllowed(r.Actor, g.AgentID, "ai:review:grant") }), nil
}
func (a *App) revokeApproval(r *request) (any, error) {
	e := r.manage(func(tx *gorm.DB) error {
		var g toolApproval
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&g, r.ID()).Error; e != nil {
			return e
		}
		if !agentAllowed(r.Actor, g.AgentID, "ai:review:grant") || !r.Actor.Admin() && r.Actor.ID != g.ReviewerID {
			return core.Denied
		}
		if g.RevokedAt != nil {
			return nil
		}
		if e := tx.Model(&g).Updates(obj{"revoked_at": time.Now(), "revoked_by": r.Actor.ID}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.grant.revoke", fmt.Sprintf("#%d · %s", g.ID, g.ToolName))
	})
	return obj{"ok": true}, e
}
