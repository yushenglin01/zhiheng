package server

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/sdk/plugin"
)

type guardRule struct {
	Name           string   `json:"name"`
	Enabled        bool     `json:"enabled"`
	Tool           string   `json:"tool,omitempty"`
	Department     string   `json:"department,omitempty"`
	AgentID        int64    `json:"agentId,omitempty"`
	Block          bool     `json:"block,omitempty"`
	DenyFiles      bool     `json:"denyFiles,omitempty"`
	ReadOnly       bool     `json:"readOnly,omitempty"`
	DenySuffixes   []string `json:"denySuffixes,omitempty"`
	DenyParameters []string `json:"denyParameters,omitempty"`
	MaxBytes       int      `json:"maxBytes,omitempty"`
}
type guardVersion struct {
	ID         int64       `json:"id"`
	Rules      []guardRule `json:"rules" gorm:"serializer:json;type:jsonb"`
	AuthorID   int64       `json:"authorId"`
	AuthorName string      `json:"authorName"`
	CreatedAt  time.Time   `json:"createdAt"`
}

func (guardVersion) TableName() string { return "ai_tool_policies" }

type policyProposal struct {
	Base  int64       `json:"base"`
	Rules []guardRule `json:"rules"`
	Token string      `json:"token,omitempty"`
}

var ruleTool = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}/[a-zA-Z][a-zA-Z0-9_.-]{0,95}$`)
var ruleSuffix = regexp.MustCompile(`^\.[a-zA-Z0-9_-]{1,15}$`)
var ruleParam = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_.-]{0,95}$`)

func (p policyProposal) validate() error {
	if p.Base < 0 || p.Rules == nil || len(p.Rules) > 48 || len(core.JSON(p.Rules)) > 32<<10 {
		return core.Bad("每版最多 48 条规则，合计 32 KiB")
	}
	unique := map[string]bool{}
	for _, r := range p.Rules {
		if !core.Text(r.Name, 48) || unique[r.Name] || r.AgentID < 0 || r.Tool != "" && !ruleTool.MatchString(r.Tool) || r.Department != "" && !core.Text(r.Department, 48) {
			return core.Bad("请检查规则名称、部门和工具标识，不可重名")
		}
		unique[r.Name] = true
		if r.MaxBytes < 0 || r.MaxBytes > 12288 || len(r.DenySuffixes) > 24 || len(r.DenyParameters) > 24 || !r.Block && !r.DenyFiles && !r.ReadOnly && r.MaxBytes == 0 && len(r.DenySuffixes) == 0 && len(r.DenyParameters) == 0 {
			return core.Bad("每条规则须至少包含一项限制，文件大小上限为 12288 字节")
		}
		for _, v := range r.DenySuffixes {
			if !ruleSuffix.MatchString(v) {
				return core.Bad("文件后缀须以点开头")
			}
		}
		for _, v := range r.DenyParameters {
			if !ruleParam.MatchString(v) {
				return core.Bad("请检查被禁止的参数名")
			}
		}
	}
	return nil
}
func latestGuard(db *gorm.DB) (guardVersion, error) {
	var v guardVersion
	e := db.Order("id DESC").Limit(1).Find(&v).Error
	if v.Rules == nil {
		v.Rules = []guardRule{}
	}
	return v, e
}
func (r guardRule) matches(tool, dept string, agent int64) bool {
	return r.Enabled && (r.Tool == "" || r.Tool == tool) && (r.Department == "" || r.Department == dept) && (r.AgentID == 0 || r.AgentID == agent)
}
func (r guardRule) denies(args map[string]any, output []plugin.File) bool {
	if r.Block {
		return true
	}
	if b, _ := args["writable"].(bool); r.ReadOnly && (b || len(output) > 0) {
		return true
	}
	for _, k := range r.DenyParameters {
		if _, ok := args[k]; ok {
			return true
		}
	}
	files := output
	if data, ok := args["files"]; ok {
		var inputs []plugin.File
		if json.Unmarshal([]byte(core.JSON(data)), &inputs) != nil {
			return r.DenyFiles || r.MaxBytes > 0 || len(r.DenySuffixes) > 0
		}
		files = append(inputs, output...)
	}
	if r.DenyFiles && len(files) > 0 {
		return true
	}
	total := 0
	for _, f := range files {
		total += len(f.Content)
		for _, ext := range r.DenySuffixes {
			if strings.HasSuffix(strings.ToLower(f.Path), strings.ToLower(ext)) {
				return true
			}
		}
	}
	return r.MaxBytes > 0 && total > r.MaxBytes
}
func (v guardVersion) blocked(d AgentRun, dept string, files []plugin.File) bool {
	var args map[string]any
	if d.ToolArguments != "" && json.Unmarshal([]byte(d.ToolArguments), &args) != nil {
		return true
	}
	for _, r := range v.Rules {
		if r.matches(d.ToolName, dept, d.AgentID) && r.denies(args, files) {
			return true
		}
	}
	return false
}
func enforceGuard(tx *gorm.DB, u core.Actor, d AgentRun, files []plugin.File) error {
	if d.Kind != "tool" {
		return nil
	}
	v, e := latestGuard(tx)
	if e != nil {
		return e
	}
	if v.blocked(d, u.Dept, files) {
		return core.Fail(403, "当前工具策略限制了这项操作，请联系管理员")
	}
	return nil
}
func (a *App) guardVersions(r *request) (any, error) {
	var items []guardVersion
	if e := r.DB.Order("id DESC").Limit(32).Find(&items).Error; e != nil {
		return nil, e
	}
	return items, nil
}
func (a *App) guardPreview(r *request) (any, error) {
	var p policyProposal
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.validate(); e != nil {
		return nil, e
	}
	if !a.limiter.Take("guard:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Fail(429, "预览过于频繁")
	}
	token := config.Random(32)
	count, blocked, added, lifted := 0, 0, 0, 0
	expires := time.Now().Add(10 * time.Minute)
	e := r.manage(func(tx *gorm.DB) error {
		v, e := latestGuard(tx)
		if e != nil {
			return e
		}
		if v.ID != p.Base {
			return core.Conflict
		}
		next := guardVersion{Rules: p.Rules}
		var sample []struct {
			AgentID                       int64
			Dept, ToolName, ToolArguments string
		}
		if e := tx.Table("ai_runs AS a").Select("a.agent_id,u.dept,a.tool_name,a.tool_arguments").Joins("JOIN users AS u ON u.id=a.user_id").Where("a.kind='tool'").Order("a.id DESC").Limit(500).Scan(&sample).Error; e != nil {
			return e
		}
		count = len(sample)
		for _, x := range sample {
			d := AgentRun{AgentID: x.AgentID, ToolName: x.ToolName, ToolArguments: x.ToolArguments}
			was, now := v.blocked(d, x.Dept, nil), next.blocked(d, x.Dept, nil)
			if now {
				blocked++
			}
			if !was && now {
				added++
			}
			if was && !now {
				lifted++
			}
		}
		if e := tx.Exec("DELETE FROM ai_tool_previews WHERE expires_at<=now() OR user_id=?", r.Actor.ID).Error; e != nil {
			return e
		}
		return tx.Exec("INSERT INTO ai_tool_previews(token_hash,user_id,user_revision,base_id,digest,expires_at) VALUES (?,?,?,?,?,?)", tokenHash(token), r.Actor.ID, r.Actor.Revision, v.ID, tokenHash(core.JSON(p.Rules)), expires).Error
	})
	return obj{"count": count, "blocked": blocked, "added": added, "lifted": lifted, "token": token, "expiresAt": expires}, e
}
func (a *App) guardPublish(r *request) (any, error) {
	var p policyProposal
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.validate(); e != nil {
		return nil, e
	}
	v := guardVersion{Rules: p.Rules, AuthorID: r.Actor.ID, AuthorName: r.Actor.Name}
	e := r.manage(func(tx *gorm.DB) error {
		prev, e := latestGuard(tx)
		if e != nil {
			return e
		}
		if p.Base != prev.ID {
			return core.Conflict
		}
		res := tx.Exec("DELETE FROM ai_tool_previews WHERE token_hash=? AND user_id=? AND user_revision=? AND base_id=? AND digest=? AND expires_at>now()", tokenHash(p.Token), r.Actor.ID, r.Actor.Revision, p.Base, tokenHash(core.JSON(p.Rules)))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Fail(409, "内容已更改或预览过期，请重新预览")
		}
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.policy.publish", fmt.Sprintf("v%d · %d 条", v.ID, len(v.Rules)))
	})
	return v, e
}
