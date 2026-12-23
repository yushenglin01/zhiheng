package server

import (
	"errors"
	"fmt"
	"slices"

	"gorm.io/gorm"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// The planning column belongs to the existing board transaction. Only the
// server populates Crew. A model can name a profession but never choose
// database IDs, credentials, approval flags or access grants.
const crewMaxActions = 6

type crewStart struct {
	Assets  *crewAssets `json:"assets,omitempty"`
	Key     string      `json:"key"`
	Goal    string      `json:"goal"`
	ModelID int64       `json:"modelId"`
	Tools   []int64     `json:"tools"`
	Share   bool        `json:"share"`
}

type crewSkill struct {
	Workspace *config.ActionSpace `json:"workspace,omitempty"`
	SkillID   int64               `json:"skillId"`
	Kind      string              `json:"kind"`
	Name      string              `json:"name"`
	Stamp     string              `json:"stamp"`
	Hosts     []string            `json:"hosts,omitempty"`
}

type crewMember struct {
	teamMember
	Ability string `json:"ability"`
}

type crewPolicy struct {
	Assets    *crewAssets  `json:"assets,omitempty"`
	ModelID   int64        `json:"modelId"`
	Skills    []crewSkill  `json:"skills"`
	Staff     []crewMember `json:"staff"` // supervisor, independent reviewer, specialists
	Revisions int          `json:"revisions"`
	Delivery  int          `json:"delivery,omitempty"`
}

func canFormCrew(u core.Actor) bool {
	if !canCreateAssistant(u) {
		return false
	}
	// A role restricted to named agents never grants access to a new one.
	for _, code := range []string{"ai:agent:view", "ai:team:view", "ai:team:manage", "ai:team:discuss"} {
		if !agentAllowed(u, 0, code) {
			return false
		}
	}
	_, e := delegatedIdentity(u, 0, "ai:team:run")
	return e == nil
}

func (c crewPolicy) allowed(u core.Actor) bool {
	if !canFormCrew(u) || len(c.Staff) < 2 || len(c.Staff) > 7 {
		return false
	}
	for _, m := range c.Staff {
		if !agentAllowed(u, m.AgentID, "ai:team:run") || !agentAllowed(u, m.AgentID, "ai:team:discuss") {
			return false
		}
	}
	return true
}

func (c crewPolicy) skill(kind string) crewSkill {
	for _, v := range c.Skills {
		if v.Kind == kind {
			return v
		}
	}
	return crewSkill{}
}

func crewStamp(cfg workerConfig) string {
	return tokenHash(core.JSON([]any{cfg.Model.ID, cfg.Model.Revision, cfg.Skill.ID, cfg.Skill.Revision, cfg.Tool.ID, cfg.Tool.Revision, cfg.providerStamp()}))
}

func (c crewPolicy) matches(cfg workerConfig) bool {
	for _, m := range c.Staff {
		if m.AgentID == cfg.Agent.ID && cfg.Agent.Revision == 1 && m.SkillID == cfg.Skill.ID {
			return c.skill(m.Ability).Stamp == crewStamp(cfg)
		}
	}
	return false
}

func (a *App) crewTools(db *gorm.DB, u core.Actor) ([]crewSkill, error) {
	out := []crewSkill{}
	user, e := delegatedIdentity(u, 0, "ai:team:run")
	if e != nil {
		return nil, e
	}
	who, err := agentIdentity(user, 0, "tool")
	if err != nil || !agentAllowed(who, 0, "ai:agent:guide") {
		return out, nil
	}
	var skills []skill
	if e := db.Where("active AND NOT archived AND kind='tool'").Order("id").Find(&skills).Error; e != nil {
		return nil, e
	}
	var local modelProfile
	if e := db.Where("builtin AND active AND provider='local'").First(&local).Error; e != nil {
		return nil, e
	}
	for _, s := range skills {
		cfg, e := a.configFor(db, assistant{ModelID: local.ID, SkillID: s.ID, RequiresReview: true}, s.ID)
		if e != nil {
			if businessFailure(e) {
				continue
			}
			return nil, e
		}
		ext := cfg.MCP.Extension
		if !ext.IsAction() || !ext.Allows(who) || !agentAllowed(who, 0, ext.Permission()) {
			continue
		}
		if ext.Workspace != nil && ext.Protocol == "sandbox" && !agentAllowed(who, 0, "ai:tool:project") && !agentAllowed(who, 0, "ai:tool:package") {
			continue
		}
		out = append(out, crewSkill{SkillID: s.ID, Kind: ext.Protocol, Name: s.Name, Stamp: crewStamp(cfg), Hosts: ext.Hosts, Workspace: ext.Workspace})
	}
	return out, nil
}

func (a *App) autonomousOptions(r *request) (any, error) {
	if !canFormCrew(r.Actor) {
		return obj{"allowed": false}, nil
	}
	var models []modelProfile
	if err := r.DB.Where("active AND provider<>'local'").Order("id").Find(&models).Error; err != nil {
		return nil, err
	}
	options := []obj{}
	for _, m := range models {
		if _, e := a.servicesFor(m); e == nil {
			options = append(options, obj{"id": m.ID, "name": m.Name})
		}
	}
	tools, e := a.crewTools(r.DB, r.Actor)
	return obj{"allowed": true, "models": options, "tools": tools, "maxActions": crewMaxActions}, e
}

func (a *App) crewResources(tx *gorm.DB, u core.Actor, p crewStart) (*crewPolicy, error) {
	var writer skill
	if e := tx.Where("builtin AND active AND code='writer' AND kind='chat'").First(&writer).Error; e != nil {
		return nil, e
	}
	cfg, e := a.configFor(tx, assistant{ModelID: p.ModelID, SkillID: writer.ID}, writer.ID)
	if e != nil {
		return nil, e
	}
	c := &crewPolicy{Assets: p.Assets, ModelID: p.ModelID, Skills: []crewSkill{{SkillID: writer.ID, Name: writer.Name, Kind: "chat", Stamp: crewStamp(cfg)}}}
	if len(p.Tools) == 0 {
		return c, c.permitAssets(tx, u)
	}
	available, e := a.crewTools(tx, u)
	if e != nil {
		return nil, e
	}
	for _, id := range p.Tools {
		i := slices.IndexFunc(available, func(s crewSkill) bool { return s.SkillID == id })
		if i < 0 || c.skill(available[i].Kind).SkillID != 0 {
			return nil, core.Bad("每类工具只能选择一个当前获准的技能")
		}
		c.Skills = append(c.Skills, available[i])
	}
	return c, c.permitAssets(tx, u)
}

func crewCode(u core.Actor, key string) string {
	return tokenHash(fmt.Sprintf("auto/%d/%s", u.ID, key))[:12]
}

// All names and duties are public role descriptions. No conversation or
// previous employee profile is inherited. Tool roles always use the local
// rule adapter, never an LLM with direct access to the executor.
func (a *App) recruit(tx *gorm.DB, u core.Actor, rid, code string, c *crewPolicy, job crewJob) error {
	binding := c.skill(job.Ability)
	if binding.SkillID == 0 || !canFormCrew(u) || !job.valid() {
		return core.Denied
	}
	emp := assistant{
		Definition: Definition{Name: job.Name + " · " + code, Code: fmt.Sprintf("crew_%s_%d", code, len(c.Staff)+1), Active: true, Revision: 1},
		ModelID:    c.ModelID, SkillID: binding.SkillID, Persona: job.Name, Goal: job.Duty,
		ExtraSkills: []int64{}, Bindings: employeeBindings{Knowledge: "off"},
	}
	kind := "chat"
	if job.Ability != "chat" {
		var local modelProfile
		if e := tx.Where("active AND builtin AND provider='local'").First(&local).Error; e != nil {
			return e
		}
		kind = "tool"
		emp.ModelID, emp.RequiresReview = local.ID, true
	}
	if e := bindEmployee(tx, &emp, nil); e != nil {
		return e
	}
	if e := a.validateEmployee(tx, emp); e != nil {
		return e
	}
	if e := tx.Create(&emp).Error; e != nil {
		return e
	}
	user, e := delegatedIdentity(u, emp.ID, "ai:team:run")
	if e != nil {
		return e
	}
	cfg, who, e := a.resolveEmployee(tx, user, emp.ID, emp.SkillID)
	if e != nil {
		return e
	}
	if cfg.Skill.Kind != kind || crewStamp(cfg) != binding.Stamp || kind == "tool" && (!agentAllowed(who, emp.ID, "ai:agent:guide") || !cfg.MCP.Extension.IsAction() || cfg.MCP.Extension.Protocol != job.Ability) {
		return core.Conflict
	}
	if e := emitEmployee(tx, &emp.Definition, "spawned"); e != nil {
		return e
	}
	c.Staff = append(c.Staff, crewMember{teamMember: teamMember{AgentID: emp.ID, SkillID: emp.SkillID, Duty: job.Duty, Name: emp.Name, Kind: kind}, Ability: job.Ability})
	return store.Audit(tx, u, "ai.agent.save", emp.Code, "success", rid)
}

func saveCrew(tx *gorm.DB, u core.Actor, rid string, t *team, c *crewPolicy) error {
	start := len(t.Config.Members)
	for _, m := range c.Staff[start:] {
		t.Config.Members = append(t.Config.Members, m.teamMember)
	}
	if !c.allowed(u) || !t.Config.allowed(u, "ai:team:manage") || !t.Config.allowed(u, "ai:agent:view") {
		return core.Denied
	}
	t.Revision++
	if e := tx.Save(t).Error; e != nil {
		return e
	}
	for _, m := range c.Staff[start:] {
		if e := tx.Exec("INSERT INTO ai_team_seats(agent_id,team_id) VALUES(?,?)", m.AgentID, t.ID).Error; e != nil {
			return e
		}
	}
	return store.Audit(tx, u, "ai.team.save", fmt.Sprint(t.ID), "success", rid)
}

func (a *App) startAutonomous(r *request) (any, error) {
	var p crewStart
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if !canFormCrew(r.Actor) {
		return nil, core.Denied
	}
	if !jobID.MatchString(p.Key) || !core.Text(p.Goal, 800) || p.ModelID <= 0 || !p.Share || len(p.Tools) > 3 || !unique(p.Tools) {
		return nil, core.Bad("请填写 800 字内的一句话目标，选择模型并确认创建员工和共享任务摘要")
	}
	var b board
	err := r.manage(func(tx *gorm.DB) error {
		fp := tokenHash(core.JSON(p))
		e := tx.Where("owner_id=? AND kind='team' AND public_key=?", r.Actor.ID, p.Key).First(&b).Error
		if e == nil {
			if !b.allows(r.Actor) || b.Fingerprint != fp || b.Planning == nil || b.Planning.Crew == nil {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		c, e := a.crewResources(tx, r.Actor, p)
		if e != nil {
			return e
		}
		code := crewCode(r.Actor, p.Key)
		for _, role := range []crewJob{
			{"协作主管", "根据目标组建团队，安排执行，核对证据并起草最终交付物", "chat"},
			{"独立复核员", "对照原始目标、已执行的结果和最新交付稿，核实准确性并列出缺口", "chat"},
		} {
			if err := a.recruit(tx, r.Actor, r.RID, code, c, role); err != nil {
				return err
			}
		}
		lead := c.Staff[0]
		t := team{Config: teamConfig{Name: "自主协作 · " + code, Enabled: true, Coordinator: true, LeadID: lead.AgentID}}
		if err := saveCrew(tx, r.Actor, r.RID, &t, c); err != nil {
			return err
		}
		b = teamBoard(r, t, teamRequest{Goal: p.Goal, Share: true, Key: p.Key})
		b.Fingerprint = fp
		b.Planning = &planConfig{Crew: c, Runtime: "crew", Mode: "react", Lead: &planLead{AgentID: lead.AgentID, SkillID: lead.SkillID}, MaxActions: crewMaxActions}
		if err := a.crewControlStep(tx, r.Actor, &b, "staff", ""); err != nil {
			return err
		}
		return a.newBoard(tx, r, &b)
	})
	return b, err
}
