package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
)

type Definition struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Note     string `json:"note"`
	Active   bool   `json:"active"`
	Builtin  bool   `json:"builtin"`
	Revision int64  `json:"revision"`
}

func (d *Definition) base() *Definition { return d }

type modelProfile struct {
	Definition
	Tune      config.Generation `json:"tune" gorm:"serializer:json;type:jsonb"`
	Selected  string            `json:"selected"`
	Provider  string            `json:"provider"`
	Fallbacks []string          `json:"fallbacks" gorm:"serializer:json;type:jsonb"`
}

func (modelProfile) TableName() string { return "ai_models" }

type skill struct {
	Archived   bool  `json:"archived,omitempty"`
	MergedInto int64 `json:"mergedInto,omitempty"`
	Definition
	Bundle   skillBundle `json:"bundle" gorm:"serializer:json;type:jsonb"`
	Kind     string      `json:"kind"`
	Template string      `json:"template"`
	Prompt   string      `json:"prompt"`
	ToolID   *int64      `json:"toolId"`
}

func (skill) TableName() string { return "ai_skills" }

type assistant struct {
	Definition
	Bindings       employeeBindings `json:"bindings" gorm:"serializer:json;type:jsonb"`
	ExtraSkills    []int64          `json:"extraSkills" gorm:"serializer:json;type:jsonb"`
	Goal           string           `json:"goal"`
	Persona        string           `json:"persona"`
	SkillID        int64            `json:"skillId"`
	ModelID        int64            `json:"modelId"`
	SourceID       *int64           `json:"sourceId"`
	RequiresReview bool             `json:"requiresReview"`
	Greeting       string           `json:"greeting"`
	Instruction    string           `json:"instruction"`
}

func (assistant) TableName() string { return "ai_agents" }

func (a *App) aiRoutes(api *gin.RouterGroup) {
	group := api.Group("/ai")
	group.GET("/rollouts", a.wrap("ai:runtime:rollout", a.rollouts))
	group.PUT("/rollouts/:code", a.wrap("ai:runtime:rollout", a.saveRollout))
	group.GET("/tracing", a.wrap("ai:runtime:observe", a.traceConfig))
	group.PUT("/tracing", a.wrap("ai:runtime:observe", a.saveTracing))
	group.POST("/tracing/test", a.wrap("ai:runtime:observe", a.probeTracing))
	group.GET("/diagnostics", a.wrap("ai:runtime:diagnose", a.diagnostics))
	group.POST("/diagnostics", a.wrap("ai:runtime:diagnose", a.diagnostics))
	api.POST("/mcp/consume/:alias", a.wrap("public", a.consumeAssertion))
	group.GET("/tool-policy", a.wrap("ai:tool:policy", a.guardVersions))
	group.POST("/tool-policy/preview", a.wrap("ai:tool:policy", a.guardPreview))
	group.PUT("/tool-policy", a.wrap("ai:tool:policy", a.guardPublish))
	group.GET("/tool-approvals", a.wrap("ai:review:grant", a.approvalList))
	group.DELETE("/tool-approvals/:id", a.wrap("ai:review:grant", a.revokeApproval))
	group.POST("/agents/:id/skill-guide", a.wrap(guideCode, a.guideSkill))
	a.studioRoutes(group)
	a.marketRoutes(group)
	a.projectRoutes(group)
	a.growthRoutes(group)
	a.skillMaintenanceRoutes(group)
	a.costRoutes(group)
	a.threadRoutes(group)
	group.GET("/agents/:id/workspace", a.wrap(employeeFileCode, a.employeeFiles))
	group.POST("/agents/:id/workspace", a.wrap(employeeFileCode, a.writeEmployeeFile))
	group.GET("/employee-files/:id", a.wrap(employeeFileCode, a.employeeFileDetail))
	group.PUT("/employee-files/:id", a.wrap(employeeFileCode, a.writeEmployeeFile))
	group.DELETE("/employee-files/:id", a.wrap(employeeFileCode, a.writeEmployeeFile))
	for _, reg := range []struct {
		path, key          string
		list, save, remove endpoint
	}{
		{"/models", "model", a.models, a.saveModel, a.removeModel},
		{"/tools", "tool", a.tools, a.saveTool, a.removeTool},
		{"/skills", "skill", a.skills, a.saveSkill, a.removeSkill},
		{"/agents", "agent", a.assistants, a.saveAssistant, a.removeAssistant},
	} {
		prefix := "ai:" + reg.key + ":"
		group.GET(reg.path, a.wrap(prefix+"view", reg.list))
		group.POST(reg.path, a.wrap(prefix+"create", reg.save))
		group.PUT(reg.path+"/:id", a.wrap(prefix+"update", reg.save))
		group.DELETE(reg.path+"/:id", a.wrap(prefix+"delete", reg.remove))
	}
	group.POST("/extensions/bridge", a.wrap("ai:tool:create", a.bridgeExtension))
	group.GET("/tool-options", a.wrap("ai:skill:create|ai:skill:update", a.toolOptions))
	group.POST("/agents/:id/route-tool", a.wrap("ai:tool:execute", a.routeTool))
	group.POST("/tools/:id/test", a.wrap("ai:tool:test", a.testTool))
	group.GET("/options", a.wrap("ai:agent:create|ai:agent:update", a.assistantOptions))
	group.POST("/models/:id/test", a.wrap("ai:model:test", a.testModel))
	group.POST("/agents/:id/run", a.wrap("ai:agent:run", a.startRun))
	group.GET("/runs", a.wrap("ai:run:view", a.runs))
	group.GET("/runs/:id/export", a.wrap("ai:agent:export", a.exportAnswer))
	group.GET("/runs/:id", a.wrap("ai:agent:run|ai:run:view", a.run))
	group.POST("/runs/:id/cancel", a.wrap("ai:run:cancel", a.cancelRun))
	group.GET("/reviews", a.wrap("ai:review:view", a.reviews))
	group.POST("/reviews/:id", a.wrap("ai:review:decide", a.review))
}

// All mutable definitions use the system management transaction, an immutable
// code and an optimistic revision. Built-ins cannot be rewritten by clients.
type definition interface{ base() *Definition }

func saveDefinition[T any, P interface {
	*T
	definition
}](r *request, kind string, validate func(P) error, check func(*gorm.DB, P, P) error) (any, error) {
	var p P = new(T)
	if e := r.BindJSON(p); e != nil {
		return nil, e
	}
	d := p.base()
	if !identifier.MatchString(d.Code) || !core.Text(d.Name, 48) || d.Note != "" && !core.Text(d.Note, 240) {
		return nil, core.Bad("请检查名称、说明及小写英文开头的编码")
	}
	if e := validate(p); e != nil {
		return nil, e
	}
	create := r.Request.Method == http.MethodPost
	err := r.manage(func(tx *gorm.DB) error {
		d.Builtin = false
		var old P
		if create {
			d.ID = 0
			d.Revision = 1
		} else {
			old = new(T)
			if e := tx.First(old, r.ID()).Error; e != nil {
				return e
			}
			b := old.base()
			if b.Builtin || d.Code != b.Code {
				return core.Denied
			}
			if d.Revision != b.Revision {
				return core.Conflict
			}
			d.ID = b.ID
			d.Revision++
		}
		if check != nil {
			if e := check(tx, p, old); e != nil {
				return e
			}
		}
		if e := tx.Save(p).Error; e != nil {
			return e
		}
		if kind == "agent" {
			phase := "spawned"
			if old != nil {
				if old.base().Active == d.Active {
					phase = ""
				} else if d.Active {
					phase = "enabled"
				} else {
					phase = "disabled"
				}
			}
			if phase != "" {
				if e := emitEmployee(tx, d, phase); e != nil {
					return e
				}
			}
		}
		return r.Audit(tx, "ai."+kind+".save", fmt.Sprintf("%s · %s · v%d · 启用=%t", d.Name, d.Code, d.Revision, d.Active))
	})
	return p, err
}
func deleteDefinition(r *request, kind string, p definition, used string) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		if e := tx.First(p, r.ID()).Error; e != nil {
			return e
		}
		d := p.base()
		if d.Builtin {
			return core.Denied
		}
		if d.Revision != rev {
			return core.Conflict
		}
		if kind == "skill" {
			if e := skillEditable(tx, d.ID); e != nil {
				return e
			}
		}
		if kind == "agent" && !agentAllowed(r.Actor, d.ID, "ai:agent:delete") {
			return core.Denied
		}
		var count int64
		if e := tx.Raw(used, map[string]any{"id": d.ID}).Scan(&count).Error; e != nil {
			return e
		}
		if count > 0 {
			return core.Bad("此项仍有关联配置或运行记录，可以停用以保留历史")
		}
		if e := tx.Delete(p).Error; e != nil {
			return e
		}
		if kind == "agent" {
			if e := emitEmployee(tx, d, "terminated"); e != nil {
				return e
			}
		}
		return r.Audit(tx, "ai."+kind+".delete", d.Code)
	})
}

type providerInfo struct {
	Health            *serviceCheck  `json:"health,omitempty"`
	Protocol          string         `json:"protocol"`
	AllowedModels     []string       `json:"allowedModels"`
	Discover          bool           `json:"discover"`
	Modalities        []string       `json:"modalities"`
	ContextLimit      int            `json:"contextLimit"`
	Concurrency       int            `json:"concurrency"`
	OutputLimit       int            `json:"outputLimit"`
	Tariff            *tariff        `json:"tariff,omitempty"`
	Price             *config.Tariff `json:"price,omitempty"`
	Alias             string         `json:"alias"`
	Name              string         `json:"name"`
	Chat              bool           `json:"chat"`
	Extract           bool           `json:"extract"`
	Stream            bool           `json:"stream"`
	DailyRequests     int            `json:"dailyRequests"`
	DailyOutputTokens int64          `json:"dailyOutputTokens"`
	FailoverTo        []string       `json:"failoverTo"`
}

func (a *App) providers() []providerInfo {
	values := []providerInfo{{Alias: "local", Name: "本地规则", Extract: true}}
	add := func(k string, p config.ModelService) {
		protocol := p.Protocol
		if protocol == "" {
			protocol = "openai"
		}
		values = append(values, providerInfo{Alias: k, Name: p.Name, Chat: true, Extract: p.KnowledgeAnswers, Stream: p.Stream, DailyRequests: p.DailyRequests, DailyOutputTokens: p.DailyOutputTokens, FailoverTo: p.FailoverTo, Discover: p.Discover, AllowedModels: p.AllowedModels, Protocol: protocol, Modalities: p.Modalities, ContextLimit: p.ContextLimit, OutputLimit: p.OutputLimit, Concurrency: p.Concurrency, Price: p.Price})
	}
	if m, ok := a.services().Provider("default"); ok {
		add("default", m)
	}
	for k, m := range a.services().Models {
		add(k, m)
	}
	sort.Slice(values[1:], func(i, j int) bool { return values[i+1].Alias < values[j+1].Alias })
	return values
}
func (a *App) models(r *request) (any, error) {
	list := []modelProfile{}
	if e := r.DB.Order("builtin DESC,id").Find(&list).Error; e != nil {
		return nil, e
	}
	providers := a.providers()
	var prices []tariff
	if r.Actor.Can("ai:model:pricing") {
		if err := r.DB.Find(&prices).Error; err != nil {
			return nil, err
		}
	}
	for i, p := range providers {
		if v, ok := a.healthFor(p.Alias).snapshot(); ok {
			providers[i].Health = &v
		}
		if !r.Actor.Can("ai:model:pricing") {
			providers[i].Price = nil
		}
		for _, price := range prices {
			if price.Service == p.Alias {
				providers[i].Tariff = &price
			}
		}
	}
	return obj{"items": list, "providers": providers}, nil
}
func (a *App) saveModel(r *request) (any, error) {
	result, err := saveDefinition[modelProfile](r, "model", func(p *modelProfile) error {
		if len(p.Selected) > 240 || strings.ContainsAny(p.Selected, "\x00\r\n") {
			return core.Bad("模型标识无效")
		}
		if p.Fallbacks == nil {
			p.Fallbacks = []string{}
		}
		if p.Active {
			if _, err := a.servicesFor(*p); err != nil {
				return err
			}
		}
		if _, ok := a.services().Provider(p.Provider); !ok && p.Active {
			return core.Bad("请选择已获准的模型服务")
		}
		if !core.Text(p.Provider, 48) {
			return core.Bad("模型别名无效")
		}
		return nil
	}, func(_ *gorm.DB, p, old *modelProfile) error {
		if !p.Active && old != nil && (old.Selected != p.Selected || core.JSON(old.Tune) != core.JSON(p.Tune)) {
			return core.Bad("停用时请保留原模型参数")
		}
		if old == nil {
			if _, e := a.resolveModel(*p); e != nil {
				return e
			}
		}
		if !p.Active && (old == nil && len(p.Fallbacks) != 0 || old != nil && !slices.Equal(old.Fallbacks, p.Fallbacks)) {
			return core.Bad("停用时请保留原备用服务")
		}
		if old != nil && p.Provider != old.Provider {
			return core.Bad("模型服务绑定后不可更改，请为新服务单独建档")
		}
		if old == nil {
			if _, ok := a.services().Provider(p.Provider); !ok {
				return core.Bad("模型服务未登记")
			}
		}
		return nil
	})
	if err == nil {
		a.requestProbes()
	}
	return result, err
}
func (a *App) removeModel(r *request) (any, error) {
	return deleteDefinition(r, "model", &modelProfile{}, "SELECT (SELECT count(*) FROM ai_agents WHERE model_id=@id OR bindings->'models' @> jsonb_build_array(CAST(@id AS bigint)))+(SELECT count(*) FROM ai_defaults WHERE model_id=@id)")
}

func (a *App) testModel(r *request) (any, error) {
	var p modelProfile
	if e := r.DB.First(&p, r.ID()).Error; e != nil {
		return nil, e
	}
	if !a.limiter.Take("ai-probe:"+r.Actor.Login, 8, time.Minute) {
		return nil, core.Fail(429, "模型测试过于频繁")
	}
	m, resolveErr := a.resolveModel(p)
	if resolveErr != nil || !p.Active {
		return nil, core.Bad("模型已停用或服务不可用")
	}
	ctx, cancel := context.WithTimeout(r.Ctx(), 20*time.Second)
	defer cancel()
	start := time.Now()
	var err error
	if p.Provider == "local" {
		_, err = (agent.Local{}).Plan(ctx, agent.Input{Source: 1, Spec: core.Spec{Metrics: []core.Metric{{Key: "cost", Name: "消耗", Level: "member"}}}, Query: "昨天消耗", Today: time.Now().In(config.Shanghai)})
	} else {
		test := modelSession{app: a, user: r.Actor, targets: []modelTarget{{p.Provider, m}}, kind: "probe", probe: true}
		_, err = test.Chat(ctx, agent.ChatInput{Message: "只回复 OK"})
		row := serviceCheck{Kind: "model", Service: p.Provider, State: "ok", Detail: "模型调用测试通过", Cause: "inference", ElapsedMS: time.Since(start).Milliseconds(), CheckedAt: time.Now()}
		if err != nil {
			row.State = "error"
			row.Detail = "模型测试失败，请核对授权、额度和配置"
		}
		if e := r.DB.Create(&row).Error; e != nil {
			return nil, e
		}
		if err == nil {
			a.healthFor(p.Provider).observed(row)
		}
	}
	if er := r.Audit(r.DB, "ai.model.test", fmt.Sprintf("%s · 成功=%t", p.Code, err == nil)); er != nil {
		return nil, er
	}
	if err != nil {
		return nil, err
	}
	return obj{"ok": true, "elapsedMs": time.Since(start).Milliseconds()}, nil
}
func (a *App) skills(r *request) (any, error) {
	list := []skill{}
	e := r.DB.Where("NOT archived").Order("builtin DESC,id").Find(&list).Error
	return list, e
}
func validateSkill(p *skill) error {
	if p.Prompt != "" && (p.Kind != "chat" || utf8.RuneCountInString(p.Prompt) > 3000 || strings.ContainsRune(p.Prompt, 0)) {
		return core.Bad("仅文本对话支持技能指令，最多 3000 字")
	}
	if !slices.Contains([]string{"data", "knowledge", "chat", "tool"}, p.Kind) {
		return core.Bad("无效的技能类型")
	}
	if p.Kind == "tool" {
		if idValue(p.ToolID) <= 0 || p.Template != "{{question}}" {
			return core.Bad("工具技能须绑定已登记的工具并使用原始提问")
		}
	} else if p.ToolID != nil {
		return core.Bad("仅工具技能可绑定工具")
	}
	if !core.Text(p.Template, 500) || strings.Count(p.Template, "{{question}}") != 1 || strings.ContainsAny(strings.ReplaceAll(p.Template, "{{question}}", ""), "{}") {
		return core.Bad("模板须包含且仅包含一个 {{question}} 占位符，不能有其他大括号")
	}
	return nil
}
func (a *App) saveSkill(r *request) (any, error) {
	return saveDefinition[skill](r, "skill", validateSkill, func(tx *gorm.DB, p, old *skill) error {
		if p.Archived || p.MergedInto != 0 {
			return core.Denied
		}
		if old != nil {
			if e := skillEditable(tx, old.ID); e != nil {
				return e
			}
		}
		if e := p.Bundle.bind(tx); e != nil {
			return e
		}
		if old == nil || p.Active || core.JSON(old.Bundle) != core.JSON(p.Bundle) {
			if e := a.checkBundle(r.Ctx(), *p); e != nil {
				return e
			}
			if p.Active && (len(p.Bundle.Module) > 0 || len(p.Bundle.Files) > 0 || len(p.Bundle.Assets) > 0) && (old == nil || core.JSON(old.Bundle) != core.JSON(p.Bundle)) {
				return core.Bad("含附件的技能需先按停用状态保存，复核后再启用")
			}
		}
		if old != nil && (old.Kind != p.Kind || idValue(old.ToolID) != idValue(p.ToolID)) {
			return core.Bad("技能类型和工具绑定不可修改")
		}
		if p.Kind == "tool" && (old == nil || p.Active) {
			var t toolBinding
			if e := tx.First(&t, *p.ToolID).Error; e != nil {
				return e
			}
			if !t.Active || !a.knownTool(t) {
				return core.Bad("所选工具不可用")
			}
		}
		return nil
	})
}
func (a *App) removeSkill(r *request) (any, error) {
	return deleteDefinition(r, "skill", &skill{}, "SELECT (SELECT count(*) FROM ai_agents WHERE skill_id=@id OR extra_skills @> jsonb_build_array(CAST(@id AS bigint)))+(SELECT count(*) FROM ai_defaults WHERE skills @> jsonb_build_array(CAST(@id AS bigint)))")
}

type workerConfig struct {
	Lessons  []learning
	Agent    assistant
	Skill    skill
	Model    modelProfile
	Services []modelTarget
	Service  config.ModelService
	Tool     toolBinding
	MCP      config.MCPService
}

func (a *App) configFor(tx *gorm.DB, p assistant, selected int64) (workerConfig, error) {
	c := workerConfig{Agent: p}
	if selected == 0 {
		selected = p.SkillID
	}
	if selected != p.SkillID && !slices.Contains(p.ExtraSkills, selected) {
		return c, core.Denied
	}
	if e := tx.First(&c.Skill, selected).Error; e != nil {
		return c, e
	}
	if c.Skill.Kind == "knowledge" && (p.Bindings.Scope == "off" || p.Bindings.Scope == "remote" && a.Cfg.Services.Knowledge.Endpoint == "") || c.Skill.Kind == "tool" && p.Bindings.Tools == "off" {
		return c, core.Bad("资源被禁用或服务未配置")
	}
	if e := tx.First(&c.Model, p.ModelID).Error; e != nil {
		return c, e
	}
	chain, e := a.servicesFor(c.Model)
	if !c.Model.Active || !c.Skill.Active || e != nil {
		return c, core.Fail(409, "关联的模型或技能不可用")
	}
	if !c.Skill.Builtin && c.Skill.Kind != "tool" {
		if err := tx.Where("skill_id=? AND state='accepted'", c.Skill.ID).Order("id").Limit(8).Find(&c.Lessons).Error; err != nil {
			return c, err
		}
	}
	if len(c.Skill.Bundle.Module) > 0 && !slices.Contains(a.Cfg.Services.ApprovedTransforms, extensions.Digest(c.Skill.Bundle.Module)) {
		return c, core.Bad("技能扩展授权已撤销")
	}
	c.Services = chain
	m := chain[0].Config
	if c.Skill.Kind == "chat" && c.Model.Provider == "local" {
		return c, core.Bad("文本对话需要已登记的内网模型")
	}

	if c.Skill.Kind == "knowledge" && !extractAllowed(chain) {
		return c, core.Bad("当前模型未获准处理文档，请选择本地规则或已获准模型")
	}
	if c.Skill.Kind == "tool" {
		if !p.RequiresReview || c.Model.Provider != "local" || c.Skill.ToolID == nil {
			return c, core.Bad("工具调用必须逐次审批，仅允许本地规则直连工具")
		}
		if e := tx.First(&c.Tool, *c.Skill.ToolID).Error; e != nil {
			return c, e
		}
		if !c.Tool.Active || !a.knownTool(c.Tool) {
			return c, core.Fail(409, "关联的工具不可用")
		}

		c.MCP = a.services().MCP[c.Tool.Service]
		if !c.MCP.Tools[c.Tool.Remote].ReadOnly && !c.MCP.Extension.IsAction() {
			return c, core.Denied
		}
		if e := a.bindSecret(tx, &c); e != nil {
			return c, e
		}
	}
	c.Service = m
	return c, nil
}

func (a *App) assistantOptions(r *request) (any, error) {
	type option struct {
		ID      int64  `json:"id"`
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		Chat    bool   `json:"chat"`
		Extract bool   `json:"extract"`
	}
	var models []modelProfile
	var skills []skill
	if e := r.DB.Where("active").Order("id").Find(&models).Error; e != nil {
		return nil, e
	}
	if e := r.DB.Where("active").Order("id").Find(&skills).Error; e != nil {
		return nil, e
	}
	ms, ss := []option{}, []option{}
	for _, m := range models {
		chain, err := a.servicesFor(m)
		if err == nil {
			ms = append(ms, option{ID: m.ID, Name: m.Name, Chat: m.Provider != "local", Extract: extractAllowed(chain)})
		}
	}
	known, err := a.availableTools(r.DB)
	if err != nil {
		return nil, err
	}
	for _, s := range skills {
		if s.Kind == "tool" && known[idValue(s.ToolID)].ID == 0 {
			continue
		}
		ss = append(ss, option{ID: s.ID, Name: s.Name, Kind: s.Kind})
	}
	d, err := a.defaults(r)
	return obj{"models": ms, "skills": ss, "defaults": d, "remoteKnowledge": a.Cfg.Services.Knowledge.Endpoint != ""}, err
}

func agentAllowed(u core.Actor, id int64, action string) bool {
	if !u.Can(action) || u.Access.Limits.Agents != nil && !slices.Contains(u.Access.Limits.Agents, id) {
		return false
	}
	for _, g := range u.Access.Grants {
		if g.Has(action) && (g.Agents == nil || slices.Contains(g.Agents, id)) {
			return true
		}
	}
	return false
}
func canCreateAssistant(u core.Actor) bool {
	return u.Can("ai:agent:create") && u.Access.Limits.Agents == nil && slices.ContainsFunc(u.Access.Grants, func(g core.Grant) bool { return g.Has("ai:agent:create") && g.Agents == nil })
}
func (a *App) saveAssistant(r *request) (any, error) {
	return saveDefinition[assistant](r, "agent", func(p *assistant) error {
		if p.ExtraSkills == nil {
			p.ExtraSkills = []int64{}
		}
		if len(p.ExtraSkills) > 7 || !unique(p.ExtraSkills) || slices.Contains(p.ExtraSkills, p.SkillID) || (p.Goal != "" && !core.Text(p.Goal, 240)) || (p.Persona != "" && !core.Text(p.Persona, 120)) {
			return core.Bad("请检查员工职责、目标和附加技能，最多绑定 8 个不同技能")
		}
		if p.SkillID <= 0 || (!p.Bindings.InheritModel && p.ModelID <= 0) || p.SourceID != nil && *p.SourceID <= 0 || p.Greeting != "" && !core.Text(p.Greeting, 240) || utf8.RuneCountInString(p.Instruction) > 2000 || strings.ContainsRune(p.Instruction, 0) {
			return core.Bad("请检查技能、模型、开场白和指令")
		}
		return nil
	}, func(tx *gorm.DB, p, old *assistant) error {
		if old == nil && !canCreateAssistant(r.Actor) || old != nil && !agentAllowed(r.Actor, p.ID, "ai:agent:update") {
			return core.Denied
		}
		if !p.Active && old != nil {
			// Permit disabling a broken employee even after a service is retired.
			if core.JSON(old.Bindings) != core.JSON(p.Bindings) || !slices.Equal(old.ExtraSkills, p.ExtraSkills) || old.Persona != p.Persona || old.Goal != p.Goal || old.ModelID != p.ModelID || old.SkillID != p.SkillID || idValue(old.SourceID) != idValue(p.SourceID) || old.Instruction != p.Instruction || old.RequiresReview != p.RequiresReview {
				return core.Bad("停用时请保留原配置")
			}
			return nil
		}
		if e := bindEmployee(tx, p, nil); e != nil {
			return e
		}
		if err := a.validateEmployee(tx, *p); err != nil {
			return err
		}
		if p.SourceID != nil {
			if _, e := loadActive(tx, *p.SourceID, r.Actor.WithAction("bi:ask:execute")); e != nil {
				return e
			}
		}
		return nil
	})
}
func (a *App) removeAssistant(r *request) (any, error) {
	return deleteDefinition(r, "agent", &assistant{}, `SELECT
 (SELECT count(*) FROM ai_runs WHERE agent_id=@id)+
 (SELECT count(*) FROM ai_team_seats WHERE agent_id=@id)+
 (SELECT count(*) FROM ai_employee_files WHERE agent_id=@id)+
 (SELECT count(*) FROM access_roles WHERE policy->'agents' @> jsonb_build_array(CAST(@id AS bigint)))+
 (SELECT count(*) FROM access_subjects WHERE limits->'agents' @> jsonb_build_array(CAST(@id AS bigint)))`)
}

// One role must authorize the employee and the business operation. Keep
// subject limits and re-use the regular plan binder and document predicates.
func agentIdentity(u core.Actor, id int64, kind string) (core.Actor, error) {
	if !agentAllowed(u, id, "ai:agent:run") {
		return u, core.Denied
	}
	code := map[string]string{"data": "bi:ask:execute", "knowledge": "knowledge:document:search", "chat": "ai:agent:run", "tool": "ai:tool:execute"}[kind]
	grants := []core.Grant{}
	for _, g := range u.Access.Grants {
		if g.Has(code) && g.Has("ai:agent:run") && (g.Agents == nil || slices.Contains(g.Agents, id)) {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 {
		return u, core.Denied
	}
	var e error
	u.Access, e = access.Compile(grants, u.Access.Limits)
	u.Action = code
	return u, e
}

type sessionModel struct {
	Reasoning  bool     `json:"reasoning"`
	ID         int64    `json:"id"`
	Name       string   `json:"name"`
	Modalities []string `json:"modalities"`
}

func effortAllowed(chain []modelTarget) bool {
	return len(chain) > 0 && !slices.ContainsFunc(chain, func(v modelTarget) bool { return !v.Config.Reasoning })
}
func sessionOption(m modelProfile, chain []modelTarget) sessionModel {
	x := sessionModel{Reasoning: effortAllowed(chain), ID: m.ID, Name: m.Name, Modalities: []string{}}
	if len(chain) > 0 {
		for _, t := range chain[0].Config.Modalities {
			if !slices.ContainsFunc(chain, func(tgt modelTarget) bool { return !slices.Contains(tgt.Config.Modalities, t) }) {
				x.Modalities = append(x.Modalities, t)
			}
		}
	}
	return x
}

type employeeSkill struct {
	Discovery string                      `json:"discovery,omitempty"`
	Guide     bool                        `json:"guide,omitempty"`
	Extension *extensionInfo              `json:"extension,omitempty"`
	Params    map[string]config.ToolParam `json:"params,omitempty"`
	CanRoute  bool                        `json:"canRoute"`
	Attach    bool                        `json:"attach"`
	Models    []sessionModel              `json:"models,omitempty"`
	CanLearn  bool                        `json:"canLearn"`
	SkillID   int64                       `json:"skillId"`
	Skill     string                      `json:"skill"`
	Kind      string                      `json:"kind"`
	Available bool                        `json:"available"`
	Run       bool                        `json:"run"`
	Sources   []int64                     `json:"sources"`
}
type employeeView struct {
	Workspace bool            `json:"workspace"`
	Plan      bool            `json:"canPlan"`
	Memory    bool            `json:"memory"`
	Skills    []employeeSkill `json:"skills"`
	assistant
	Skill     string  `json:"skill"`
	Model     string  `json:"model"`
	Kind      string  `json:"kind"`
	Available bool    `json:"available"`
	Run       bool    `json:"run"`
	Edit      bool    `json:"edit"`
	Remove    bool    `json:"remove"`
	Sources   []int64 `json:"sources"`
}

func (a *App) assistants(r *request) (any, error) {
	return a.employeeChoices(r, "")
}
func (a *App) employeeChoices(r *request, delegation string) (any, error) {
	var rows []assistant
	if e := r.DB.Order("builtin DESC,id").Find(&rows).Error; e != nil {
		return nil, e
	}
	var skills []skill
	var models []modelProfile
	if e := r.DB.Find(&skills).Error; e != nil {
		return nil, e
	}
	if e := r.DB.Find(&models).Error; e != nil {
		return nil, e
	}
	tools, err := a.availableTools(r.DB)
	if err != nil {
		return nil, err
	}
	bySkill := map[int64]skill{}
	byModel := map[int64]modelProfile{}
	for _, p := range skills {
		bySkill[p.ID] = p
	}
	for _, p := range models {
		byModel[p.ID] = p
	}
	out := []employeeView{}
	cache := map[string][]int64{}
	for _, p := range rows {
		if !agentAllowed(r.Actor, p.ID, "ai:agent:view") {
			continue
		}
		actor := r.Actor
		if delegation != "" {
			var scopeError error
			actor, scopeError = delegatedIdentity(actor, p.ID, delegation)
			if scopeError != nil {
				continue
			}
		}
		update := agentAllowed(r.Actor, p.ID, "ai:agent:update")
		remove := agentAllowed(r.Actor, p.ID, "ai:agent:delete")
		if !p.Active && !update && !remove {
			continue
		}
		m := byModel[p.ModelID]
		chain, modelErr := a.servicesFor(m)
		v := employeeView{assistant: p, Workspace: p.Active && agentAllowed(actor, p.ID, employeeFileCode) && agentAllowed(actor, p.ID, "ai:agent:run"), Plan: agentAllowed(r.Actor, p.ID, "ai:plan:run"), Memory: agentAllowed(r.Actor, p.ID, "ai:agent:memory"), Model: m.Name, Edit: update && !p.Builtin, Remove: remove && !p.Builtin, Sources: []int64{}}
		for _, skillID := range p.skillIDs() {
			s := bySkill[skillID]
			known := modelErr == nil
			switch s.Kind {
			case "tool":
				known = known && p.RequiresReview && m.Provider == "local" && tools[idValue(s.ToolID)].ID != 0
			case "chat":
				known = known && m.Provider != "local"
			case "knowledge":
				known = known && extractAllowed(chain) && p.Bindings.Scope != "off" && (p.Bindings.Scope != "remote" || a.Cfg.Services.Knowledge.Endpoint != "")
			}
			option := employeeSkill{SkillID: s.ID, Skill: s.Name, Kind: s.Kind, Available: p.Active && known && m.Active && s.Active, Sources: []int64{}}
			who, err := agentIdentity(actor, p.ID, s.Kind)
			option.Run = option.Available && err == nil
			option.Guide = option.Run && agentAllowed(actor, p.ID, guideCode) && delegation == "" && (s.Kind == "tool" || s.Kind == "chat" && !p.RequiresReview)
			if option.Run && s.Kind == "chat" {
				option.Attach = agentAllowed(r.Actor, p.ID, "ai:agent:attach")
				option.CanRoute = option.Attach && delegation == "" && agentAllowed(r.Actor, p.ID, "ai:agent:route")
				option.Models = []sessionModel{sessionOption(m, chain)}
				for _, id := range p.Bindings.Models {
					alt := byModel[id]
					if services, err := a.servicesFor(alt); err == nil && alt.Active {
						option.Models = append(option.Models, sessionOption(alt, services))
					}
				}
			}
			if option.Run && s.Kind == "tool" {
				t := tools[idValue(s.ToolID)]
				service := a.services().MCP[t.Service]
				option.Discovery = service.Discovery
				if service.Extension != nil {
					option.Run = service.Extension.Allows(actor)
					if service.Extension.IsAction() {
						option.Guide = false
						option.Run = option.Run && agentAllowed(who, p.ID, service.Extension.Permission())
					}
					option.Available = option.Run
					if option.Run {
						option.Extension = extInfo(service.Extension)
						if !extensionFiles(actor, p.ID) {
							option.Extension.ReadFiles = false
							option.Extension.WriteFiles = false
						}
					}
				}
				option.Params = service.Tools[t.Remote].Params
			}
			option.CanLearn = option.Run && !s.Builtin && s.Kind != "tool" && agentAllowed(r.Actor, p.ID, "ai:agent:teach")
			if option.Run && s.Kind == "data" {
				key := core.JSON(who.Access.Grants)
				ids, ok := cache[key]
				if !ok {
					_, ids, err = visibleCatalog(r.DB, who)
					if err != nil {
						return nil, err
					}
					cache[key] = ids
				}
				for _, id := range ids {
					if p.SourceID == nil || *p.SourceID == id {
						option.Sources = append(option.Sources, id)
					}
				}
				option.Run = len(option.Sources) > 0
			}

			if skillID == p.SkillID {
				v.Skill, v.Kind, v.Available, v.Run, v.Sources = option.Skill, option.Kind, option.Available, option.Run, option.Sources
			}
			v.Skills = append(v.Skills, option)
		}
		if !update {
			v.Instruction = ""
			v.Bindings = employeeBindings{}
			v.SourceID = nil
		}
		out = append(out, v)
	}
	return obj{"items": out, "create": canCreateAssistant(r.Actor)}, nil
}
