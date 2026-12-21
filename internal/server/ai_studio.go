package server

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

func (a *App) studioRoutes(group *gin.RouterGroup) {
	a.connectionRoutes(group)
	a.factRoutes(group)
	group.GET("/agents/:id/memory", a.wrap("ai:agent:memory", a.memories))
	group.POST("/agents/:id/memory", a.wrap("ai:agent:memory", a.saveMemory))
	group.GET("/agents/:id/memory-hub", a.wrap("ai:agent:memory", a.memoryHub))
	group.PUT("/agents/:id/memory-hub", a.wrap("ai:agent:memory", a.configureMemory))
	group.POST("/agents/:id/memory-import", a.wrap("ai:agent:memory", a.archiveMemory))
	group.POST("/memory-inbox/:id", a.wrap("ai:agent:memory", a.decideMemory))
	group.POST("/memory/:id/link", a.wrap("ai:agent:memory", a.linkMemory))
	group.DELETE("/memory-links/:id", a.wrap("ai:agent:memory", a.unlinkMemory))
	group.DELETE("/memory/:id", a.wrap("ai:agent:memory", a.deleteMemory))
	group.GET("/defaults", a.wrap("ai:agent:create|ai:agent:update", a.defaults))
	group.PUT("/defaults", a.wrap("ai:agent:defaults", a.saveDefaults))
	group.GET("/library", a.wrap("ai:agent:create", a.library))
	group.GET("/templates", a.wrap("ai:agent:template", a.templates))
	group.POST("/agents/:id/template", a.wrap("ai:agent:template", a.snapshot))
	group.DELETE("/templates/:id", a.wrap("ai:agent:template", a.deleteTemplate))
	group.GET("/skills/:id/versions", a.wrap("ai:skill:view", a.skillHistory))
	group.GET("/skills/:id/package", a.wrap("ai:skill:view", a.skillPackage))
	group.POST("/skills/preview", a.wrap("ai:skill:create", a.previewSkill))
	group.GET("/runs/:id/stream", a.wrap("ai:agent:run|ai:run:view", a.watchRun))
	group.POST("/runtime/operations", a.wrap("ai:runtime:operations", a.exportOperations))
	group.PUT("/runs/:id/transcript", a.wrap("ai:agent:export", a.shareTranscript))
	group.GET("/runtime/decisions", a.wrap("ai:runtime:decisions", a.decisionHistory))
	group.PUT("/runtime/decisions", a.wrap("ai:runtime:decisions", a.changeDecision))
	group.GET("/runtime/recovery", a.wrap(recoveryCode, a.recoverableRuns))
	group.POST("/runtime/recovery", a.wrap(recoveryCode, a.forceRecover))
	group.GET("/runtime", a.wrap("ai:runtime:view", a.runtime))
	group.POST("/runtime/:id/stop", a.wrap("ai:runtime:cancel", a.stopExecution))
}

type modelTarget struct {
	Alias  string
	Config config.ModelService
}

func (a *App) servicesFor(profile modelProfile) ([]modelTarget, error) {
	m, err := a.resolveModel(profile)
	if err != nil {
		return nil, err
	}
	if len(profile.Fallbacks) > 3 || !unique(profile.Fallbacks) {
		return nil, core.Bad("请确认主服务和至多三个不同的备用服务")
	}
	out := []modelTarget{{profile.Provider, m}}
	for _, k := range profile.Fallbacks {
		p, ok := a.services().Provider(k)
		if !ok || profile.Provider == "local" || k == "local" || k == profile.Provider || !slices.Contains(m.FailoverTo, k) {
			return nil, core.Bad("备用模型不在该服务获准的切换清单内")
		}
		if !profile.Tune.ValidFor(p) {
			return nil, core.Bad("生成参数与备用服务不兼容")
		}
		p.Tune = profile.Tune
		out = append(out, modelTarget{k, p})
	}
	return out, nil
}

func extractAllowed(chain []modelTarget) bool {
	return len(chain) > 0 && !slices.ContainsFunc(chain, func(m modelTarget) bool { return !m.Config.KnowledgeAnswers })
}
func (p assistant) skillIDs() []int64 { return append([]int64{p.SkillID}, p.ExtraSkills...) }
func (a *App) validateEmployee(tx *gorm.DB, p assistant) error {
	data, chat := false, false
	for _, id := range p.skillIDs() {
		if id <= 0 {
			return core.Bad("请检查绑定的技能")
		}
		c, e := a.configFor(tx, p, id)
		if e != nil {
			return e
		}
		data = data || c.Skill.Kind == "data"
		chat = chat || c.Skill.Kind == "chat"
	}
	if !data && p.SourceID != nil {
		return core.Bad("没有问数技能时不能绑定数据源")
	}
	if len(p.Bindings.Models) > 0 {
		if !chat {
			return core.Bad("指定会话备选模型前需要绑定文本技能")
		}
		for _, id := range p.Bindings.Models {
			if id <= 0 || id == p.ModelID {
				return core.Bad("请移除重复的备选模型")
			}
			var m modelProfile
			if e := tx.Where("active").First(&m, id).Error; e != nil {
				return core.Bad("所选会话模型不可用")
			}
			if _, e := a.servicesFor(m); e != nil || m.Provider == "local" {
				return core.Bad("备选模型未启用文本对话")
			}
		}
	}
	if !chat && p.Instruction != "" {
		return core.Bad("请先绑定文本对话技能")
	}
	return nil
}

type employeeTemplate struct {
	Shared      bool      `json:"shared"`
	Description string    `json:"description"`
	ID          int64     `json:"id"`
	OwnerID     int64     `json:"-"`
	Name        string    `json:"name"`
	SourceID    *int64    `json:"sourceId,omitempty"`
	Snapshot    string    `json:"-"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (employeeTemplate) TableName() string { return "ai_templates" }

// A template is a private or explicitly published configuration. It excludes
// memberships, API secrets, execution results, knowledge or memory.
func (a *App) snapshot(r *request) (any, error) {
	var p struct {
		Shared        bool   `json:"shared"`
		Description   string `json:"description"`
		IncludeGuides bool   `json:"includeGuides"`
		Name          string `json:"name"`
		Revision      int64  `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Shared && !agentAllowed(r.Actor, r.ID(), "ai:agent:publish") {
		return nil, core.Denied
	}
	if !core.Text(p.Name, 48) || p.Description != "" && !core.Text(p.Description, 240) {
		return nil, core.Bad("模板名称应为 1 至 48 字")
	}
	var v employeeTemplate
	err := r.manage(func(tx *gorm.DB) error {
		if !canCreateAssistant(r.Actor) || !agentAllowed(r.Actor, r.ID(), "ai:agent:update") || !agentAllowed(r.Actor, r.ID(), "ai:agent:template") {
			return core.Denied
		}
		var emp assistant
		if e := tx.First(&emp, r.ID()).Error; e != nil {
			return e
		}
		if emp.Revision != p.Revision {
			return core.Conflict
		}
		if e := a.validateEmployee(tx, emp); e != nil {
			return e
		}
		if emp.SourceID != nil {
			if _, e := loadActive(tx, *emp.SourceID, r.Actor.WithAction("bi:ask:execute")); e != nil {
				return e
			}
		}
		var n int64
		if e := tx.Model(&employeeTemplate{}).Where("owner_id=?", r.Actor.ID).Count(&n).Error; e != nil {
			return e
		}
		if n >= 100 {
			return core.Bad("最多保留 100 份个人模板")
		}
		id := emp.ID
		emp.Definition = Definition{Note: emp.Note, Active: true}
		if !p.IncludeGuides {
			emp.Bindings.Guides = nil
		}
		v = employeeTemplate{Shared: p.Shared, Description: p.Description, Name: p.Name, OwnerID: r.Actor.ID, SourceID: &id, Snapshot: core.JSON(emp)}
		if e := tx.Create(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.template.save", fmt.Sprintf("%s · #%d", p.Name, id))
	})
	return v, err
}
func (a *App) templates(r *request) (any, error) {
	if !canCreateAssistant(r.Actor) {
		return nil, core.Denied
	}
	var rows []employeeTemplate
	if e := r.DB.Where("owner_id=? AND NOT shared", r.Actor.ID).Order("id DESC").Find(&rows).Error; e != nil {
		return nil, e
	}
	out := []obj{}
	for _, x := range rows {
		if x.SourceID != nil && (!agentAllowed(r.Actor, *x.SourceID, "ai:agent:update") || !agentAllowed(r.Actor, *x.SourceID, "ai:agent:template")) {
			continue
		}
		var emp assistant
		if err := json.Unmarshal([]byte(x.Snapshot), &emp); err != nil {
			return nil, err
		}
		if emp.SourceID != nil {
			if _, e := loadActive(r.DB, *emp.SourceID, r.Actor.WithAction("bi:ask:execute")); e != nil {
				out = append(out, obj{"id": x.ID, "name": x.Name, "createdAt": x.CreatedAt, "available": false})
				continue
			}
		}
		v, issues := a.inspectTemplate(r.DB, r.Actor, emp)
		out = append(out, obj{"id": x.ID, "name": x.Name, "description": x.Description, "createdAt": x.CreatedAt, "employee": v, "issues": issues, "remove": true, "available": len(issues) == 0})
	}
	return out, nil
}
func (a *App) deleteTemplate(r *request) (any, error) {
	err := r.manage(func(tx *gorm.DB) error {
		res := tx.Where("owner_id=? OR (shared AND ?)", r.Actor.ID, agentAllowed(r.Actor, 0, "ai:agent:publish")).Delete(&employeeTemplate{}, r.ID())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Missing
		}
		return r.Audit(tx, "ai.template.delete", fmt.Sprint(r.ID()))
	})
	return obj{"ok": true}, err
}

type skillVersion struct {
	Bundle    skillBundle `json:"bundle" gorm:"serializer:json;type:jsonb"`
	Revision  int64       `json:"revision"`
	Name      string      `json:"name"`
	Note      string      `json:"note"`
	Prompt    string      `json:"prompt"`
	Template  string      `json:"template"`
	Active    bool        `json:"active"`
	CreatedAt time.Time   `json:"createdAt"`
}

func (a *App) skillHistory(r *request) (any, error) {
	out := []skillVersion{}
	e := r.DB.Table("ai_skill_versions").Where("skill_id=?", r.ID()).Order("revision DESC").Limit(100).Find(&out).Error
	return out, e
}

// Support only a small declarative SKILL.md subset. Reject unknown fields and
// executable/tool metadata. Package imports always start disabled.
type skillHeader struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Title       string `yaml:"title,omitempty"`
	Kind        string `yaml:"kind,omitempty"`
	Template    string `yaml:"template,omitempty"`
}

func parsePackage(raw string) (skill, error) {
	var v skill
	invalid := core.Bad("请提供有效的 SKILL.md，仅支持名称、描述、标题、类型、输入模板和文本指令")
	if !utf8.ValidString(raw) || len(raw) > 32<<10 || strings.ContainsRune(raw, 0) {
		return v, invalid
	}
	raw = strings.ReplaceAll(strings.TrimPrefix(raw, "\uFEFF"), "\r\n", "\n")
	front, ok := strings.CutPrefix(raw, "---\n")
	if !ok {
		return v, invalid
	}
	meta, body, ok := strings.Cut(front, "\n---\n")
	if !ok || len(meta) > 8192 {
		return v, invalid
	}
	var h skillHeader
	dec := yaml.NewDecoder(strings.NewReader(meta))
	dec.KnownFields(true)
	if dec.Decode(&h) != nil || dec.Decode(new(any)) != io.EOF || !identifier.MatchString(h.Name) {
		return v, invalid
	}
	if h.Title == "" {
		h.Title = h.Name
	}
	if h.Kind == "" {
		h.Kind = "chat"
	}
	if h.Template == "" {
		h.Template = "{{question}}"
	}
	if h.Kind == "tool" || !core.Text(h.Title, 48) || h.Description != "" && !core.Text(h.Description, 240) {
		return v, invalid
	}
	v = skill{Definition: Definition{Code: h.Name, Name: h.Title, Note: h.Description}, Kind: h.Kind, Template: h.Template, Prompt: strings.TrimSpace(body)}
	if e := validateSkill(&v); e != nil {
		return v, e
	}
	return v, nil
}
func (a *App) previewSkill(r *request) (any, error) {
	var p struct {
		Content string `json:"content"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return parsePackage(p.Content)
}
func (a *App) skillPackage(r *request) (any, error) {
	var s skill
	if e := r.DB.First(&s, r.ID()).Error; e != nil {
		return nil, e
	}
	if s.Kind == "tool" {
		return nil, core.Bad("工具绑定须在所在环境单独登记")
	}
	desc, e := skillDescriptor(s)
	if e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "ai.skill.export", s.Code); e != nil {
		return nil, e
	}
	return obj{"content": desc}, nil
}
