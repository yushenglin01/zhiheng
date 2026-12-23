package server

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
)

func (a *App) teamRoutes(api *gin.RouterGroup) {
	g := api.Group("/ai")
	for _, r := range []struct {
		method, path, code string
		f                  endpoint
	}{
		{"GET", "/teams", "view", a.teams}, {"POST", "/teams", "manage", a.saveTeam},
		{"GET", "/teams/autonomous", "manage", a.autonomousOptions},
		{"POST", "/teams/autonomous", "manage", a.startAutonomous},
		{"PUT", "/teams/:id", "manage", a.saveTeam}, {"DELETE", "/teams/:id", "manage", a.archiveTeam},
		{"POST", "/teams/:id/plan", "run", a.planTeam}, {"POST", "/teams/:id/start", "run", a.startTeam},
		{"GET", "/team-runs", "view", a.listBoards("team")}, {"GET", "/team-runs/:id", "view", a.readBoard("team")},
		{"GET", "/team-runs/:id/member", "view", a.memberHistory},
		{"GET", "/team-runs/:id/delivery", "view", a.exportCrewDelivery},
		{"POST", "/team-runs/:id/action", "run", a.boardAction("team")},
	} {
		g.Handle(r.method, r.path, a.wrap("ai:team:"+r.code, r.f))
	}
}

type teamMember struct {
	AgentID int64  `json:"agentId"`
	SkillID int64  `json:"skillId"`
	Duty    string `json:"duty"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
}
type teamConfig struct {
	Name        string       `json:"name"`
	Note        string       `json:"note"`
	LeadID      int64        `json:"leadId"`
	Coordinator bool         `json:"coordinator"`
	Members     []teamMember `json:"members" gorm:"serializer:json;type:jsonb"`
	Enabled     bool         `json:"enabled"`
}
type team struct {
	ID        int64      `json:"id"`
	Config    teamConfig `gorm:"embedded" json:"config"`
	Revision  int64      `json:"revision"`
	Archived  bool       `json:"-"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
	CanRun    bool       `json:"canRun" gorm:"-"`
	CanManage bool       `json:"canManage" gorm:"-"`
}

func (team) TableName() string { return "ai_teams" }
func (t teamConfig) member(id int64) teamMember {
	for _, m := range t.Members {
		if m.AgentID == id {
			return m
		}
	}
	return teamMember{}
}
func (t teamConfig) allowed(u core.Actor, code string) bool {
	for _, m := range t.Members {
		if !agentAllowed(u, m.AgentID, code) {
			return false
		}
	}
	return len(t.Members) > 1
}
func (a *App) teams(r *request) (any, error) {
	var all []team
	if e := formedTeams(r.DB).Where("NOT archived").Order("id DESC").Find(&all).Error; e != nil {
		return nil, e
	}
	out := []team{}
	for _, t := range all {
		if !t.Config.allowed(r.Actor, "ai:team:view") {
			continue
		}
		t.CanManage = t.Config.allowed(r.Actor, "ai:team:manage")
		t.CanRun = t.Config.Enabled && t.Config.allowed(r.Actor, "ai:team:run")
		out = append(out, t)
	}
	return out, nil
}

// A crew is reserved from the first controller job until the roster is
// published. Never let a concurrent manual run bind to the two starter seats
// and immediately become stale when the controller adds specialists.
func formedTeams(db *gorm.DB) *gorm.DB {
	return db.Where(`NOT EXISTS (SELECT 1 FROM ai_boards b WHERE b.team_id=ai_teams.id
		AND b.next_at IS NOT NULL AND b.planning->>'runtime'='crew' AND b.planning->>'phase'='staff')`)
}
func lockedTeam(tx *gorm.DB, r *request, rev int64) (team, error) {
	var t team
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("NOT archived").First(&t, r.ID()).Error; e != nil {
		return t, e
	}
	if !t.Config.allowed(r.Actor, "ai:team:manage") {
		return t, core.Denied
	}
	if t.Revision != rev {
		return t, core.Conflict
	}
	var n int64
	if e := tx.Model(&board{}).Where("team_id=? AND state NOT IN ('completed','cancelled','expired','denied')", t.ID).Count(&n).Error; e != nil {
		return t, e
	}
	if n > 0 {
		return t, core.Fail(409, "还有团队任务未结束，请先完成或取消")
	}
	if e := tx.Exec("DELETE FROM ai_team_seats WHERE team_id=?", t.ID).Error; e != nil {
		return t, e
	}
	return t, nil
}
func (a *App) saveTeam(r *request) (any, error) {
	var p struct {
		Revision int64      `json:"revision"`
		Config   teamConfig `json:"config"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	c := p.Config
	if !core.Text(c.Name, 48) || c.Note != "" && !core.Text(c.Note, 240) || len(c.Members) < 2 || len(c.Members) > 12 || c.LeadID < 1 || c.member(c.LeadID).AgentID == 0 {
		return nil, core.Bad("请填写团队名称，选择 2 至 12 名成员及一名负责人")
	}
	var t team
	err := r.manage(func(tx *gorm.DB) error {
		if r.Request.Method == "PUT" {
			old, e := lockedTeam(tx, r, p.Revision)
			if e != nil {
				return e
			}
			t = old
		} else if p.Revision != 0 {
			return core.Conflict
		}
		seen := []int64{}
		for i, m := range c.Members {
			if m.AgentID <= 0 || m.SkillID <= 0 || slices.Contains(seen, m.AgentID) || !core.Text(m.Duty, 120) {
				return core.Bad("请为每位成员指定一项技能和职责，不可重复加入")
			}
			if !agentAllowed(r.Actor, m.AgentID, "ai:team:manage") || !agentAllowed(r.Actor, m.AgentID, "ai:agent:view") {
				return core.Denied
			}
			var emp assistant
			if e := tx.First(&emp, m.AgentID).Error; e != nil {
				return e
			}
			if !emp.Active || emp.SkillID != m.SkillID && !slices.Contains(emp.ExtraSkills, m.SkillID) {
				return core.Bad("员工已停用或未绑定该技能")
			}
			var skill skill
			if e := tx.Where("active").First(&skill, m.SkillID).Error; e != nil {
				return e
			}
			m.Kind, m.Name = skill.Kind, emp.Name
			c.Members[i] = m
			seen = append(seen, m.AgentID)
		}
		var n int64
		if e := tx.Table("ai_team_seats").Where("agent_id IN ?", seen).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return core.Fail(409, "员工已属于其他团队，请先在原团队中移出")
		}
		if e := tx.Model(&team{}).Where("NOT archived AND id<>? AND lower(name)=lower(?)", t.ID, c.Name).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return core.Fail(409, "当前团队名称已使用")
		}
		t.Revision++
		t.Config = c
		if e := tx.Save(&t).Error; e != nil {
			return e
		}
		for _, id := range seen {
			if e := tx.Exec("INSERT INTO ai_team_seats(agent_id,team_id) VALUES(?,?)", id, t.ID).Error; e != nil {
				return e
			}
		}
		return r.Audit(tx, "ai.team.save", fmt.Sprint(t.ID))
	})
	return t, err
}
func (a *App) archiveTeam(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		t, e := lockedTeam(tx, r, rev)
		if e != nil {
			return e
		}
		if e = tx.Model(&t).Updates(obj{"archived": true, "enabled": false, "revision": t.Revision + 1}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.team.archive", fmt.Sprint(t.ID))
	})
}
func activeTeam(db *gorm.DB, u core.Actor, id, revision int64) (team, error) {
	var t team
	if e := db.Where("NOT archived AND enabled").First(&t, id).Error; e != nil {
		return t, e
	}
	if !t.Config.allowed(u, "ai:team:run") {
		return t, core.Denied
	}
	if revision != t.Revision {
		return t, core.Conflict
	}
	return t, nil
}

type teamRequest struct {
	ParentRunID *int64      `json:"parentRunId,omitempty"`
	Revision    int64       `json:"revision"`
	Goal        string      `json:"goal"`
	Criteria    string      `json:"criteria"`
	Limits      string      `json:"limits"`
	SourceID    *int64      `json:"sourceId"`
	Share       bool        `json:"share"`
	Inspect     bool        `json:"inspect"`
	Rounds      int         `json:"rounds"`
	Key         string      `json:"key"`
	Tasks       []workOrder `json:"tasks"`
}

func (p teamRequest) check() error {
	if !core.Text(p.Goal, 1000) || p.Criteria != "" && !core.Text(p.Criteria, 500) || p.Limits != "" && !core.Text(p.Limits, 500) || p.SourceID != nil && *p.SourceID <= 0 || p.Rounds < 0 || p.Rounds > 3 || p.Rounds > 0 && !p.Share || len(p.Tasks) > 16 {
		return core.Bad("目标限 1000 字，验收标准和限制各 500 字。启用模型讨论后最多 3 轮")
	}
	return nil
}
func (a *App) teamPlan(tx *gorm.DB, u core.Actor, t team, p teamRequest) ([]workOrder, error) {
	var count int64
	if err := formedTeams(tx).Model(&team{}).Where("id=?", t.ID).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, core.Fail(409, "主管正在组建团队，请稍后刷新")
	}
	if p.Share && !t.Config.allowed(u, "ai:team:discuss") {
		return nil, core.Denied
	}
	tasks := p.Tasks
	if len(tasks) == 0 {
		var err error
		tasks, err = decompose(t.Config, p)
		if err != nil {
			return nil, err
		}
	}
	if len(tasks) == 0 || len(tasks) > 16 {
		return nil, core.Bad("一次拆分需为 1 至 16 项任务，请减少讨论轮次或合并步骤")
	}
	for i, v := range tasks {
		m := t.Config.member(v.AgentID)
		if m.AgentID == 0 || v.SkillID != m.SkillID || v.AgentID == t.Config.LeadID && t.Config.Coordinator && m.Kind != "chat" {
			return nil, core.Denied
		}
		if e := v.valid(i); e != nil {
			return nil, e
		}
		if v.Consult && (!p.Share || m.Kind != "chat") {
			return nil, core.Bad("讨论步骤只能选择已授权的文本成员")
		}
	}
	return tasks, nil
}
func (a *App) planTeam(r *request) (any, error) {
	var p teamRequest
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.check(); e != nil {
		return nil, e
	}
	t, e := activeTeam(r.DB, r.Actor, r.ID(), p.Revision)
	if e != nil {
		return nil, e
	}
	tasks, e := a.teamPlan(r.DB, r.Actor, t, p)
	if e != nil {
		return nil, e
	}
	b := teamBoard(r, t, p)
	if e = a.checkSteps(r.DB, r.Actor, &b, tasks, len(p.Tasks) == 0); e != nil {
		return nil, e
	}
	return tasks, nil
}
func teamBoard(r *request, t team, p teamRequest) board {
	now := time.Now()
	b := board{ParentRunID: p.ParentRunID, OwnerID: r.Actor.ID, OwnerRevision: r.Actor.Revision, Kind: "team", TeamID: &t.ID, TeamRevision: t.Revision, PublicKey: p.Key, Fingerprint: tokenHash(core.JSON([]any{t.ID, p})), Goal: p.Goal, Criteria: p.Criteria, Limits: p.Limits, Title: t.Config.Name, Share: p.Share, Inspect: p.Inspect, State: "working", RequestID: r.RID, Revision: 1, NextAt: &now, ExpiresAt: now.Add(7 * 24 * time.Hour)}
	b.record(0, t.Config.member(t.Config.LeadID).Name, "lead", "接收目标并分配任务")
	return b
}
func (a *App) startTeam(r *request) (any, error) {
	var p teamRequest
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if e := p.check(); e != nil {
		return nil, e
	}
	if !jobID.MatchString(p.Key) {
		return nil, core.Bad("请提供有效请求编号")
	}
	var b board
	err := r.manage(func(tx *gorm.DB) error {
		t, e := activeTeam(tx, r.Actor, r.ID(), p.Revision)
		if e != nil {
			return e
		}
		created := teamBoard(r, t, p)
		e = tx.Where("owner_id=? AND kind=? AND public_key=?", r.Actor.ID, "team", p.Key).First(&b).Error
		if e == nil {
			if b.Fingerprint != created.Fingerprint || !b.allows(r.Actor) {
				return core.Conflict
			}
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		tasks, e := a.teamPlan(tx, r.Actor, t, p)
		if e != nil {
			return e
		}
		b = created
		if e = a.addSteps(tx, r.Actor, &b, tasks); e != nil {
			return e
		}
		return a.newBoard(tx, r, &b)
	})
	return b, err
}

func teamFollowup(a *App, tx *gorm.DB, u core.Actor, b *board, p intervention) error {
	t, e := activeTeam(tx, u, idValue(b.TeamID), b.TeamRevision)
	if e != nil {
		return e
	}
	q := teamRequest{Goal: strings.TrimSpace(p.Message), SourceID: p.SourceID, Share: b.Share, Tasks: p.Tasks, Rounds: p.Rounds}
	if e = q.check(); e != nil {
		return e
	}
	tasks, e := a.teamPlan(tx, u, t, q)
	if e != nil {
		return e
	}
	base := len(b.Steps)
	for i := range tasks {
		for j := range tasks[i].Needs {
			tasks[i].Needs[j] += base
		}
		if b.Share && t.Config.member(tasks[i].AgentID).Kind == "chat" && len(tasks[i].Needs) == 0 {
			tasks[i].Consult = true
			for j := max(0, base-6); j < base; j++ {
				tasks[i].Needs = append(tasks[i].Needs, j+1)
			}
		}
	}
	if e = a.addSteps(tx, u, b, tasks); e != nil {
		return e
	}
	b.record(0, u.Name, "follow", p.Message)
	b.State = "working"
	return nil
}
