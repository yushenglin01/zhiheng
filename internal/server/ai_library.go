package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"gorm.io/gorm"
	"zhiheng/internal/core"
)

type playbook struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}
type employeeBindings struct {
	Models       []int64    `json:"models,omitempty"`
	InheritModel bool       `json:"inheritModel,omitempty"`
	Skills       string     `json:"skills,omitempty"`
	Tools        string     `json:"tools,omitempty"`
	Knowledge    string     `json:"knowledge,omitempty"`
	Scope        string     `json:"scope,omitempty"`
	Guides       []playbook `json:"guides,omitempty"`
}
type employeeDefaults struct {
	ID        int64   `json:"-"`
	Revision  int64   `json:"revision"`
	ModelID   int64   `json:"modelId"`
	Skills    []int64 `json:"skills" gorm:"serializer:json;type:jsonb"`
	Knowledge string  `json:"knowledge"`
}

func (employeeDefaults) TableName() string { return "ai_defaults" }

func (b employeeBindings) inherited() bool {
	return b.InheritModel || b.Skills == "inherit" || b.Tools == "inherit" || b.Knowledge == "inherit"
}
func (b employeeBindings) validate() error {
	if len(b.Models) > 6 || !unique(b.Models) {
		return core.Bad("最多选择六个不同的会话模型")
	}
	for _, mode := range []string{b.Skills, b.Tools} {
		if !slices.Contains([]string{"", "custom", "inherit", "off"}, mode) {
			return core.Bad("无效的附加技能或工具策略")
		}
	}
	if !slices.Contains([]string{"", "all", "local", "remote", "off", "inherit"}, b.Knowledge) || len(b.Guides) > 4 {
		return core.Bad("知识范围不正确或工作手册超过 4 篇")
	}
	titles := map[string]bool{}
	size := 0
	for _, x := range b.Guides {
		size += utf8.RuneCountInString(x.Body)
		if !core.Text(x.Title, 48) || titles[x.Title] || strings.TrimSpace(x.Body) == "" || size > 4000 || strings.ContainsRune(x.Body, 0) {
			return core.Bad("手册需有独立标题与正文，正文合计最多 4000 字")
		}
		titles[x.Title] = true
	}
	return nil
}
func (a *App) defaults(r *request) (any, error) {
	var d employeeDefaults
	err := r.DB.First(&d, 1).Error
	return d, err
}

// Materialize inherited references under the administration lock. A changed
// effective binding increments the employee revision and invalidates approvals.
func bindEmployee(tx *gorm.DB, p *assistant, defaults *employeeDefaults) error {
	b := &p.Bindings
	if err := b.validate(); err != nil {
		return err
	}
	if b.inherited() && defaults == nil {
		defaults = new(employeeDefaults)
		if e := tx.First(defaults, 1).Error; e != nil {
			return e
		}
	}
	if b.InheritModel {
		p.ModelID = defaults.ModelID
	}
	b.Scope = b.Knowledge
	if b.Knowledge == "inherit" {
		b.Scope = defaults.Knowledge
	}
	ids := append([]int64{}, p.skillIDs()...)
	if b.Tools == "inherit" || b.Skills == "inherit" {
		ids = append(ids, defaults.Skills...)
	}
	var ss []skill
	if e := tx.Where("id IN ?", ids).Find(&ss).Error; e != nil {
		return e
	}
	byID := map[int64]string{}
	for _, s := range ss {
		byID[s.ID] = s.Kind
	}
	if byID[p.SkillID] == "" {
		return core.Bad("主技能不存在")
	}
	if byID[p.SkillID] == "tool" && b.Tools == "off" || byID[p.SkillID] == "knowledge" && b.Scope == "off" {
		return core.Bad("主技能与资源禁用策略冲突，请先更换主技能")
	}
	next := []int64{}
	for i, id := range ids[1:] {
		inherited := i >= len(p.ExtraSkills)
		kind := byID[id]
		if kind == "" {
			return core.Bad(fmt.Sprintf("关联技能 #%d 缺失，请先修复依赖", id))
		}
		mode := b.Skills
		if kind == "tool" {
			mode = b.Tools
		}
		if id == p.SkillID || mode == "off" || (mode == "inherit") != inherited || (b.Scope == "off" && kind == "knowledge") {
			continue
		}
		if !slices.Contains(next, id) {
			next = append(next, id)
		}
	}
	if len(next) > 7 {
		return core.Bad("合并组织默认配置后超过 7 个附加技能")
	}
	p.ExtraSkills = next
	return nil
}
func (a *App) saveDefaults(r *request) (any, error) {
	var p employeeDefaults
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !canCreateAssistant(r.Actor) || !agentAllowed(r.Actor, 0, "ai:agent:defaults") {
		return nil, core.Denied
	}
	if p.ModelID < 1 || len(p.Skills) > 7 || !unique(p.Skills) || !slices.Contains([]string{"all", "local", "remote", "off"}, p.Knowledge) {
		return nil, core.Bad("请检查默认资源")
	}
	if p.Skills == nil {
		p.Skills = []int64{}
	}
	changed := 0
	err := r.manage(func(tx *gorm.DB) error {
		var old employeeDefaults
		if e := tx.First(&old, 1).Error; e != nil {
			return e
		}
		if old.Revision != p.Revision {
			return core.Conflict
		}
		var m modelProfile
		if e := tx.Where("active").First(&m, p.ModelID).Error; e != nil {
			return e
		}
		if _, e := a.servicesFor(m); e != nil {
			return e
		}
		if p.Knowledge == "remote" && a.Cfg.Services.Knowledge.Endpoint == "" {
			return core.Bad("未登记内网知识库")
		}
		for _, id := range p.Skills {
			var s skill
			if id <= 0 || tx.Where("active").First(&s, id).Error != nil {
				return core.Bad("默认技能缺失或已停用")
			}
			if s.Kind == "tool" {
				var t toolBinding
				if s.ToolID == nil || tx.Where("active").First(&t, *s.ToolID).Error != nil || !a.knownTool(t) {
					return core.Bad("默认工具不可用")
				}
			}
		}
		var employees []assistant
		if e := tx.Where("bindings <> '{}'::jsonb").Find(&employees).Error; e != nil {
			return e
		}
		for _, v := range employees {
			if !v.Bindings.inherited() {
				continue
			}
			before := core.JSON(v)
			if e := bindEmployee(tx, &v, &p); e != nil {
				return e
			}
			if before == core.JSON(v) {
				continue
			}
			if !agentAllowed(r.Actor, v.ID, "ai:agent:update") {
				return core.Denied
			}
			if v.Active {
				if err := a.validateEmployee(tx, v); err != nil {
					_, msg := core.Public(err)
					return core.Bad("请先调整「" + v.Name + "」的继承配置，" + msg)
				}
			}
			v.Revision++
			if e := tx.Save(&v).Error; e != nil {
				return e
			}
			changed++
		}
		p.ID = 1
		p.Revision++
		if e := tx.Save(&p).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.defaults.update", fmt.Sprintf("v%d · 更新 %d 名员工", p.Revision, changed))
	})
	return obj{"defaults": p, "changed": changed}, err
}

func (a *App) inspectTemplate(tx *gorm.DB, u core.Actor, p assistant) (*assistant, []string) {
	issues := []string{}
	if p.SourceID != nil {
		if _, err := loadActive(tx, *p.SourceID, u.WithAction("bi:ask:execute")); err != nil {
			return nil, []string{"绑定的数据源不可用或未获授权"}
		}
	}
	if err := bindEmployee(tx, &p, nil); err != nil {
		_, msg := core.Public(err)
		return nil, []string{msg}
	}
	for _, id := range p.skillIDs() {
		if _, e := a.configFor(tx, p, id); e != nil {
			_, msg := core.Public(e)
			issues = append(issues, fmt.Sprintf("技能 #%d · %s", id, msg))
		}
	}
	if len(issues) == 0 {
		if err := a.validateEmployee(tx, p); err != nil {
			_, msg := core.Public(err)
			issues = append(issues, msg)
		}
	}
	return &p, issues
}

type preset struct{ Title, Persona, Goal, Skill string }

var hiring = []preset{
	{"通用助手", "日常办公助手", "整理内部资料、处理日常问题并核对数据", "lookup"},
	{"产品助理", "产品需求分析师", "梳理用户场景、需求假设和验收条件", "writer"},
	{"研究分析师", "研究分析师", "对照内部资料核实结论并保留出处", "lookup"},
	{"客服助理", "客户支持专员", "从授权的服务手册中查找答复与升级流程", "lookup"},
	{"数据分析师", "经营分析师", "查询授权指标，检查时间与口径", "metrics"},
	{"代码审查员", "开发质量工程师", "检查提交片段的正确性、可维护性与测试覆盖", "writer"},
}

func (a *App) library(r *request) (any, error) {
	if !canCreateAssistant(r.Actor) {
		return nil, core.Denied
	}
	var rows []employeeTemplate
	if err := r.DB.Where("shared").Order("id DESC").Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := []obj{}
	for _, x := range rows {
		var emp assistant
		if err := json.Unmarshal([]byte(x.Snapshot), &emp); err != nil {
			return nil, err
		}
		v, errors := a.inspectTemplate(r.DB, r.Actor, emp)
		out = append(out, obj{"id": x.ID, "name": x.Name, "description": x.Description, "createdAt": x.CreatedAt, "employee": v, "issues": errors, "available": len(errors) == 0, "remove": x.OwnerID == r.Actor.ID || agentAllowed(r.Actor, 0, "ai:agent:publish")})
	}
	var ms []modelProfile
	if err := r.DB.Where("active").Order("id").Find(&ms).Error; err != nil {
		return nil, err
	}
	var local, chat int64
	for _, m := range ms {
		if _, err := a.servicesFor(m); err != nil {
			continue
		}
		if m.Provider == "local" {
			local = m.ID
		} else if chat == 0 {
			chat = m.ID
		}
	}
	var skills []skill
	if err := r.DB.Where("builtin").Find(&skills).Error; err != nil {
		return nil, err
	}
	ids := map[string]int64{}
	for _, s := range skills {
		ids[s.Code] = s.ID
	}
	for i, x := range hiring {
		v := assistant{Definition: Definition{Active: true, Note: x.Goal}, Persona: x.Persona, Goal: x.Goal, SkillID: ids[x.Skill], ModelID: local, ExtraSkills: []int64{}, Greeting: "我是" + x.Title + "，请告诉我你的任务。"}
		if i == 0 {
			v.ExtraSkills = []int64{ids["metrics"]}
		}
		if x.Skill == "writer" {
			v.ModelID = chat
			v.Instruction = "先确认材料与目标，再逐项列出依据、建议和需要人工确认的问题。"
		}
		emp, issues := a.inspectTemplate(r.DB, r.Actor, v)
		if v.ModelID == 0 {
			issues = []string{"需要已启用的内网对话模型"}
		}
		out = append(out, obj{"id": -(i + 1), "name": x.Title, "builtin": true, "description": x.Goal, "employee": emp, "issues": issues, "available": len(issues) == 0})
	}
	return out, nil
}
