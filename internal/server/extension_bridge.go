package server

import (
	"fmt"
	"gorm.io/gorm"
	"slices"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

type extensionInfo struct {
	Workspace  *config.ActionSpace `json:"workspace,omitempty"`
	Name       string              `json:"name"`
	Version    string              `json:"version"`
	Protocol   string              `json:"protocol"`
	Runtime    string              `json:"runtime"`
	Hosts      []string            `json:"hosts,omitempty"`
	ReadFiles  bool                `json:"readFiles"`
	WriteFiles bool                `json:"writeFiles"`
}

func extInfo(p *config.Extension) *extensionInfo {
	if p == nil {
		return nil
	}
	runtime := "WASI"
	if p.Socket != "" {
		runtime = "隔离进程"
	}
	if p.IsAction() {
		runtime = map[string]string{"web_search": "Exa", "browser": "Chromium", "sandbox": "Docker"}[p.Protocol]
	}
	return &extensionInfo{Workspace: p.Workspace, Name: p.Name, Version: p.Version, Protocol: p.Protocol, Runtime: runtime, Hosts: p.Hosts, ReadFiles: p.ReadFiles, WriteFiles: p.WriteFiles}
}

func extensionFiles(u core.Actor, id int64) bool {
	who, e := agentIdentity(u, id, "tool")
	return e == nil && agentAllowed(who, id, "ai:agent:attach")
}
func mayBridge(u core.Actor) bool {
	return canCreateAssistant(u) && u.Can("ai:tool:create") && u.Can("ai:skill:create") && slices.ContainsFunc(u.Access.Grants, func(g core.Grant) bool {
		return g.Agents == nil && g.Has("ai:agent:create") && g.Has("ai:tool:create") && g.Has("ai:skill:create")
	})
}

// An extension can only be activated through an approved registry alias. Create
// all three definitions atomically with the same review policy as manual setup.
func (a *App) bridgeExtension(r *request) (any, error) {
	if !mayBridge(r.Actor) {
		return nil, core.Denied
	}
	var p struct {
		Service string `json:"service"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	reg, ok := a.services().Extensions[p.Service]
	if !ok || !reg.Allows(r.Actor) {
		return nil, core.Denied
	}
	base := Definition{Active: true, Revision: 1, Name: reg.Name, Code: "ext_" + p.Service, Note: fmt.Sprintf("受控扩展 · %s · %s", reg.Protocol, reg.Version)}
	if !identifier.MatchString(base.Code) {
		return nil, core.Bad("请缩短扩展别名")
	}
	tool := toolBinding{Definition: base, Service: p.Service, Remote: "run"}
	var emp assistant
	e := r.manage(func(tx *gorm.DB) error {
		if !a.knownTool(tool) {
			return core.Denied
		}
		var m modelProfile
		if e := tx.Where("code='local' AND builtin AND active").Take(&m).Error; e != nil {
			return e
		}
		if e := tx.Create(&tool).Error; e != nil {
			return e
		}
		sk := skill{Definition: base, Kind: "tool", ToolID: &tool.ID, Template: "{{question}}"}
		if e := validateSkill(&sk); e != nil {
			return e
		}
		if e := tx.Create(&sk).Error; e != nil {
			return e
		}
		emp = assistant{Definition: base, RequiresReview: true, SkillID: sk.ID, ModelID: m.ID, ExtraSkills: []int64{}, Greeting: "提交任务后，由另一名审批人核对输入。", Bindings: employeeBindings{Tools: "custom", Skills: "custom", Knowledge: "off"}}
		if e := bindEmployee(tx, &emp, nil); e != nil {
			return e
		}
		if e := a.validateEmployee(tx, emp); e != nil {
			return e
		}
		if e := tx.Create(&emp).Error; e != nil {
			return e
		}
		if e := emitEmployee(tx, &emp.Definition, "spawned"); e != nil {
			return e
		}
		return r.Audit(tx, "ai.extension.bridge", fmt.Sprintf("%s · 工具 #%d · 技能 #%d · 员工 #%d", p.Service, tool.ID, sk.ID, emp.ID))
	})
	return obj{"toolId": tool.ID, "skillId": emp.SkillID, "agentId": emp.ID}, e
}
