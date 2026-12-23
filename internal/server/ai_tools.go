package server

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"sort"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type toolBinding struct {
	Definition
	Service string `json:"service"`
	Remote  string `json:"remote"`
}

func (toolBinding) TableName() string { return "ai_tools" }

type target struct {
	Extension *extensionInfo `json:"extension,omitempty"`
	Transport string         `json:"transport"`
	Timeout   int            `json:"timeout"`
	Service   string         `json:"service"`
	Remote    string         `json:"remote"`
	config.MCPDefinition
}

// Snapshot only the identity of the endpoint and its nonsecret contract.
// Rotating a credential without changing the approved endpoint is allowed.
func (c workerConfig) providerStamp() string {
	identity := []any{c.Model.Provider, c.Service.Name, c.Service.Endpoint, c.Service.KnowledgeAnswers}
	for _, fallback := range c.Services[1:] {
		m := fallback.Config
		identity = append(identity, fallback.Alias, m.Name, m.Endpoint, m.KnowledgeAnswers)
	}
	for _, v := range c.Services {
		p := v.Config
		if p.Protocol != "" && p.Protocol != "openai" || len(p.Modalities) > 0 || p.Tune != (config.Generation{}) || p.ContextLimit != 0 || p.OutputLimit != 0 {
			identity = append(identity, []any{v.Alias, p.Protocol, p.Tune, p.Modalities, p.ContextLimit, p.OutputLimit})
		}
	}
	if c.Skill.Kind == "tool" {
		identity = append(identity, c.Tool.Service, c.Tool.Remote, c.MCP.Endpoint, c.MCP.Tools[c.Tool.Remote])
		if c.MCP.CredentialVersion != 0 {
			identity = append(identity, "credential", c.MCP.CredentialVersion)
		}
		if c.MCP.DelegationSeed != "" {
			identity = append(identity, "mcp-delegation-v1")
		}
		if c.MCP.Extension != nil {
			identity = append(identity, c.MCP.Extension)
		}
		if c.MCP.Transport != "" && c.MCP.Transport != "streamable_http" {
			identity = append(identity, c.MCP.Transport, c.MCP.PostPath, c.MCP.Module, c.MCP.Digest)
		}
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(core.JSON(identity))))
}

func (a *App) knownTool(p toolBinding) bool {
	svc := a.services().MCP[p.Service]
	d, ok := svc.Tools[p.Remote]
	return ok && (d.ReadOnly || svc.Extension.IsAction())
}

func (a *App) tools(r *request) (any, error) {
	list := []toolBinding{}
	if e := r.DB.Order("id").Find(&list).Error; e != nil {
		return nil, e
	}
	targets := []target{}
	keys := map[string]string{}
	for k, s := range a.services().MCP {
		if s.Extension != nil && !s.Extension.Allows(r.Actor) {
			continue
		}
		if s.DelegationSeed != "" && r.Actor.Can("ai:tool:update") {
			if priv, e := assertionKey(s); e == nil {
				keys[k] = base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))
			}
		}
		for name, d := range s.Tools {
			targets = append(targets, target{Extension: extInfo(s.Extension), Service: k, Remote: name, MCPDefinition: d, Transport: s.Transport, Timeout: s.Timeout})
		}
	}
	sort.Slice(targets, func(i, j int) bool {
		if targets[i].Service != targets[j].Service {
			return targets[i].Service < targets[j].Service
		}
		return targets[i].Remote < targets[j].Remote
	})
	return obj{"items": list, "targets": targets, "verificationKeys": keys, "bridge": mayBridge(r.Actor)}, nil
}

func (a *App) saveTool(r *request) (any, error) {
	return saveDefinition[toolBinding](r, "tool", func(p *toolBinding) error {
		if !core.Text(p.Service, 48) || !core.Text(p.Remote, 96) {
			return core.Bad("请选择已登记的工具")
		}
		return nil
	}, func(_ *gorm.DB, p, old *toolBinding) error {
		if old != nil && (old.Service != p.Service || old.Remote != p.Remote) {
			return core.Bad("工具绑定不可更改，请重新登记")
		}
		if ext := a.services().MCP[p.Service].Extension; ext != nil && !ext.Allows(r.Actor) {
			return core.Denied
		}
		if (p.Active || old == nil) && !a.knownTool(*p) {
			return core.Bad("工具未登记或未获授权")
		}
		return nil
	})
}
func (a *App) removeTool(r *request) (any, error) {
	return deleteDefinition(r, "tool", &toolBinding{}, "SELECT count(*) FROM ai_skills WHERE tool_id=@id")
}

func (a *App) availableTools(tx *gorm.DB) (map[int64]toolBinding, error) {
	var rows []toolBinding
	if e := tx.Where("active").Find(&rows).Error; e != nil {
		return nil, e
	}
	known := map[int64]toolBinding{}
	for _, v := range rows {
		if a.knownTool(v) {
			known[v.ID] = v
		}
	}
	return known, nil
}

func (a *App) toolOptions(r *request) (any, error) {
	known, e := a.availableTools(r.DB)
	if e != nil {
		return nil, e
	}
	type item struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	out := []item{}
	for _, v := range known {
		out = append(out, item{v.ID, v.Name})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (a *App) testTool(r *request) (any, error) {
	if !a.limiter.Take("tool-probe:"+r.Actor.Login, 8, time.Minute) {
		return nil, core.Fail(429, "工具校验过于频繁")
	}
	var p toolBinding
	if e := r.DB.First(&p, r.ID()).Error; e != nil {
		return nil, e
	}
	if !p.Active || !a.knownTool(p) {
		return nil, core.Bad("工具已停用或服务不可用")
	}
	chosen := a.services().MCP[p.Service]
	start := time.Now()
	_, err := a.invokeTool(r.Ctx(), chosen, agent.ToolRequest{Name: p.Remote, User: r.Actor, CheckOnly: true})
	if e := r.Audit(r.DB, "ai.tool.test", fmt.Sprintf("%s · 成功=%t", p.Code, err == nil)); e != nil {
		return nil, e
	}
	if err != nil {
		return nil, err
	}
	return obj{"ok": true, "elapsedMs": time.Since(start).Milliseconds()}, nil
}
