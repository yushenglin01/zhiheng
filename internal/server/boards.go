package server

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/office"
	"zhiheng/internal/planning"
	"zhiheng/internal/store"
)

// Boards contain instructions, checkpoints and references to the source jobs.
// The original answer is always read under its current authorization.
type board struct {
	ParentRunID   *int64       `json:"parentRunId,omitempty"`
	ParentAgentID *int64       `json:"parentAgentId,omitempty"`
	Planning      *planConfig  `json:"planning,omitempty" gorm:"serializer:json;type:jsonb"`
	Policy        *goalPolicy  `json:"policy,omitempty" gorm:"serializer:json;type:jsonb"`
	ID            int64        `json:"id"`
	OwnerID       int64        `json:"-"`
	OwnerRevision int64        `json:"-"`
	Kind          string       `json:"kind"`
	TeamID        *int64       `json:"teamId,omitempty"`
	TeamRevision  int64        `json:"teamRevision,omitempty"`
	PublicKey     string       `json:"-"`
	Fingerprint   string       `json:"-"`
	Title         string       `json:"title"`
	Goal          string       `json:"goal"`
	Criteria      string       `json:"criteria"`
	Limits        string       `json:"limits"`
	Share         bool         `json:"share"`
	Inspect       bool         `json:"inspect"`
	State         string       `json:"state"`
	Issue         string       `json:"issue"`
	Steps         []workStep   `json:"steps" gorm:"serializer:json;type:jsonb"`
	Journal       []checkpoint `json:"journal" gorm:"serializer:json;type:jsonb"`
	Revision      int64        `json:"revision"`
	RequestID     string       `json:"-"`
	NextAt        *time.Time   `json:"nextAt,omitempty"`
	ExpiresAt     time.Time    `json:"expiresAt"`
	CreatedAt     time.Time    `json:"createdAt"`
	UpdatedAt     time.Time    `json:"updatedAt"`
}

func (board) TableName() string { return "ai_boards" }

type checkpoint struct {
	At      time.Time `json:"at"`
	Step    int       `json:"step,omitempty"`
	Who     string    `json:"who"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}
type workOrder struct {
	AgentID   int64          `json:"agentId"`
	SkillID   int64          `json:"skillId"`
	SourceID  *int64         `json:"sourceId,omitempty"`
	Title     string         `json:"title"`
	Question  string         `json:"question"`
	Needs     []int          `json:"needs"`
	Consult   bool           `json:"consult,omitempty"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

func (v workOrder) valid(prior int) error {
	if v.AgentID < 1 || v.SkillID < 1 || v.SourceID != nil && *v.SourceID <= 0 || !core.Text(v.Title, 64) || !core.Text(v.Question, 1600) || len(v.Needs) > 8 || v.Consult && len(v.Needs) == 0 || len(core.JSON(v.Arguments)) > 16384 {
		return core.Bad("请填写有效的任务标题、说明和执行人。讨论须引用前置任务")
	}
	for i, n := range v.Needs {
		if n < 1 || n > prior || slices.Contains(v.Needs[:i], n) {
			return core.Bad("前置依赖必须为之前的不同任务，最多 8 项")
		}
	}
	return nil
}

type workStep struct {
	Drill    *planning.Drill `json:"drill,omitempty"`
	PlanRole string          `json:"planRole,omitempty"`
	Option   int             `json:"option,omitempty"`
	Round    int             `json:"round,omitempty"`
	Hint     string          `json:"hint,omitempty"`
	Supplied string          `json:"supplied,omitempty"`
	Task     workOrder       `json:"task"`
	Agent    string          `json:"agent"`
	Kind     string          `json:"kind"`
	Stamp    string          `json:"stamp"`
	State    string          `json:"state"`
	JobID    int64           `json:"jobId,omitempty"`
	Past     []int64         `json:"past,omitempty"`
	Feedback string          `json:"feedback,omitempty"`
	Issue    string          `json:"issue,omitempty"`
}

func (b *board) record(step int, who, kind, msg string) {
	b.Journal = append(b.Journal, checkpoint{time.Now(), step, who, kind, msg})
	if len(b.Journal) > 320 {
		b.Journal = b.Journal[len(b.Journal)-320:]
	}
}
func ownBoards(tx *gorm.DB, u core.Actor, kind string) *gorm.DB {
	return tx.Where("owner_id=? AND owner_revision=? AND kind=?", u.ID, u.Revision, kind)
}
func (a *App) newBoard(tx *gorm.DB, r *request, b *board) error {
	if err := a.attachBoard(tx, r.Actor, b); err != nil {
		return err
	}
	var pending int64
	if e := tx.Model(&board{}).Where("owner_id=? AND state NOT IN ('completed','cancelled','denied','expired')", b.OwnerID).Count(&pending).Error; e != nil {
		return e
	}
	if pending >= 20 {
		return core.Fail(429, "尚有 20 项未结束，请处理或取消再试")
	}
	if e := tx.Create(b).Error; e != nil {
		return e
	}
	return r.Audit(tx, "ai."+b.Kind+".start", fmt.Sprint(b.ID))
}
func (b board) code() string { return "ai:" + b.Kind + ":run" }

// Single-grant intersection is applied both when a task is staged and when
// a worker or reader re-opens it. A management role never widens a query.
func delegatedIdentity(u core.Actor, id int64, code string) (core.Actor, error) {
	if !agentAllowed(u, id, code) {
		return u, core.Denied
	}
	var grants []core.Grant
	for _, g := range u.Access.Grants {
		if g.Has(code) && g.Has("ai:agent:run") && (g.Agents == nil || slices.Contains(g.Agents, id)) {
			grants = append(grants, g)
		}
	}
	if len(grants) == 0 {
		return u, core.Denied
	}
	var err error
	u.Access, err = access.Compile(grants, u.Access.Limits)
	return u, err
}
func (b board) allows(u core.Actor) bool {
	if b.ParentAgentID != nil && !agentAllowed(u, *b.ParentAgentID, b.code()) || !b.planAccess(u) || b.OwnerID != u.ID || b.OwnerRevision != u.Revision || !u.Can(b.code()) {
		return false
	}
	for _, s := range b.Steps {
		if !agentAllowed(u, s.Task.AgentID, b.code()) || b.Share && !agentAllowed(u, s.Task.AgentID, "ai:"+b.Kind+":discuss") {
			return false
		}
	}
	return true
}
func (a *App) currentAssignment(db *gorm.DB, u core.Actor, d AgentRun) error {
	var b board
	if e := db.Where("owner_id=? AND owner_revision=? AND state IN ('working','paused') AND expires_at>now()", u.ID, u.Revision).First(&b, idValue(d.BoardID)).Error; e != nil {
		return e
	}
	if !b.allows(u) || d.Delegation != b.code() || !slices.ContainsFunc(b.Steps, func(v workStep) bool { return v.JobID == d.ID && v.Task.AgentID == d.AgentID }) {
		return core.Denied
	}
	if b.Kind == "team" {
		_, e := activeTeam(db, u, idValue(b.TeamID), b.TeamRevision)
		return e
	}
	return nil
}
func (a *App) stageAssignment(tx *gorm.DB, u core.Actor, b *board, s *workStep) (AgentRun, error) {
	var d AgentRun
	v := s.Task
	user, e := delegatedIdentity(u, v.AgentID, b.code())
	if e != nil {
		return d, e
	}
	cfg, _, e := a.resolveEmployee(tx, user, v.AgentID, v.SkillID)
	if e != nil {
		return d, e
	}
	q := v.Question
	if b.Policy != nil && strings.Contains(q, "{{input}}") {
		val := s.Supplied
		if val == "" {
			val = "待补充"
		}
		q = strings.ReplaceAll(q, "{{input}}", val)
	}
	if v.Consult && (!b.Share || cfg.Skill.Kind != "chat" || !agentAllowed(u, v.AgentID, "ai:"+b.Kind+":discuss")) {
		return d, core.Denied
	}
	if cfg.Skill.Kind == "chat" {
		q = "任务目标 " + b.Goal + "\n职责 " + q
		if b.Criteria != "" {
			q += "\n验收标准 " + b.Criteria
		}
		if b.Limits != "" {
			q += "\n限制 " + b.Limits
		}
		if s.Hint != "" {
			q += "\n产物要求 " + s.Hint
		}
		if s.Feedback != "" {
			q += "\n修订反馈 " + s.Feedback
		}
		if len([]rune(q)) > 4000 {
			return d, core.Bad("合并任务背景后超过 4000 字，请缩短说明")
		}
	}
	if e = a.prepareRun(tx, user, v.AgentID, b.RequestID, runInput{Question: q, SkillID: v.SkillID, SourceID: v.SourceID, Arguments: v.Arguments}, &d); e != nil {
		return d, e
	}
	d.Delegation = b.code()
	d.PlanRole = s.PlanRole
	if b.Planning != nil && b.Planning.Crew != nil && s.PlanRole != "" {
		if !b.Planning.Crew.matches(cfg) {
			return d, core.Fail(409, "自主协作的岗位、模型或工具已变更，请重新组队")
		}
	} else if b.Planning != nil && s.PlanRole != "" && s.PlanRole != "action" && triggerStamp(d) != b.Planning.LeadStamp {
		return d, core.Conflict
	}
	stamp := tokenHash(core.JSON([]any{flowStamp(d), idValue(d.ReleaseID), d.ToolRevision, d.ToolArguments}))
	if b.Policy != nil && strings.Contains(v.Question, "{{input}}") {
		stamp = tokenHash(core.JSON([]any{triggerStamp(d), idValue(d.ReleaseID), d.ToolArguments}))
	}
	if s.Stamp != "" && s.Stamp != stamp {
		return d, core.Fail(409, "任务配置或数据版本已发生改变")
	}
	if s.Drill != nil {
		if e := b.bindDrill(tx, user, s, &d); e != nil {
			return d, e
		}
	}
	s.Agent = d.AgentName
	s.Kind = d.Kind
	s.Stamp = stamp
	return d, nil
}
func (a *App) addSteps(tx *gorm.DB, u core.Actor, b *board, tasks []workOrder) error {
	return a.checkSteps(tx, u, b, tasks, false)
}

func (a *App) checkSteps(tx *gorm.DB, u core.Actor, b *board, tasks []workOrder, draft bool) error {
	if len(tasks) < 1 || len(b.Steps)+len(tasks) > 48 {
		return core.Bad("每个任务板最多 48 项，请适当拆分")
	}
	for _, v := range tasks {
		if e := v.valid(len(b.Steps)); e != nil {
			return e
		}
		s := workStep{Task: v, State: "waiting"}
		// The planner returns the form before the user can fill its fields.
		// Only this read-only draft may leave required action arguments blank.
		if draft && len(v.Arguments) == 0 && !v.Consult {
			user, e := delegatedIdentity(u, v.AgentID, b.code())
			if e != nil {
				return e
			}
			cfg, _, e := a.resolveEmployee(tx, user, v.AgentID, v.SkillID)
			if e != nil {
				return e
			}
			if cfg.MCP.Extension.IsAction() {
				b.Steps = append(b.Steps, s)
				continue
			}
		}
		if b.Policy != nil {
			s.Hint = b.Policy.Checks[len(b.Steps)].Hint()
		}
		if _, e := a.stageAssignment(tx, u, b, &s); e != nil {
			return e
		}
		b.Steps = append(b.Steps, s)
	}
	return nil
}
func (a *App) listBoards(kind string) endpoint {
	return func(r *request) (any, error) {
		var all []board
		if e := ownBoards(r.DB, r.Actor, kind).Order("id DESC").Limit(100).Find(&all).Error; e != nil {
			return nil, e
		}
		out := []obj{}
		for _, b := range all {
			if !b.allows(r.Actor) {
				continue
			}
			done := 0
			for _, s := range b.Steps {
				if s.State == "accepted" {
					done++
				}
			}
			item := obj{"id": b.ID, "kind": b.Kind, "parentRunId": b.ParentRunID, "goal": b.Goal, "title": b.Title, "teamId": b.TeamID, "revision": b.Revision, "state": b.State, "done": done, "total": len(b.Steps), "updatedAt": b.UpdatedAt}
			if p := b.Planning; p != nil {
				item["runtime"] = p.Runtime
				item["mode"] = p.Mode
				item["round"] = p.Round
			}
			out = append(out, item)
		}
		return out, nil
	}
}
func (a *App) readBoard(kind string) endpoint {
	return func(r *request) (any, error) {
		var b board
		if e := ownBoards(r.DB, r.Actor, kind).First(&b, r.ID()).Error; e != nil {
			return nil, e
		}
		if !b.allows(r.Actor) {
			return nil, core.Denied
		}
		result := obj{"board": b}
		if r.Query("summary") == "1" {
			return result, nil
		}
		answers := map[int]aiAnswer{}
		for i, s := range b.Steps {
			if s.PlanRole == "decision" || s.PlanRole == "staff" || s.PlanRole == "dispatch" || s.JobID <= 0 || s.State != "accepted" && s.State != "inspect" {
				continue
			}
			d, ans, e := a.boardAnswer(r.Ctx(), r.DB, r.Actor, b.ID, s.JobID)
			if e != nil {
				return nil, e
			}
			if d.AgentID != s.Task.AgentID || d.Delegation != b.code() {
				return nil, core.Denied
			}
			if len(d.ContextIDs) > 0 {
				if _, e := a.discussionContext(r.Ctx(), r.DB, r.Actor, d); e != nil {
					return nil, e
				}
			}
			if s.PlanRole == "review" {
				ans.Text = reviewText(ans.Text)
			}
			if s.PlanRole == "draft" && b.Planning != nil && b.Planning.Crew != nil {
				ans.Brief = office.BriefBlocks(ans.Text)
			}
			answers[i+1] = ans
		}
		result["answers"] = answers
		if len(answers) > 0 {
			if e := r.Audit(r.DB, "ai."+b.Kind+".read", fmt.Sprint(b.ID)); e != nil {
				return nil, e
			}
		}
		return result, store.Fresh(r.DB, r.Actor)
	}
}
func (a *App) boardAnswer(ctx context.Context, db *gorm.DB, u core.Actor, boardID, jobID int64) (AgentRun, aiAnswer, error) {
	var d AgentRun
	var ans aiAnswer
	if e := db.Where("board_id=? AND user_id=? AND user_revision=? AND state='succeeded'", boardID, u.ID, u.Revision).First(&d, jobID).Error; e != nil {
		return d, ans, e
	}
	_, who, e := a.authorizeRun(db, u, d)
	if e != nil {
		return d, ans, e
	}
	if json.Unmarshal([]byte(d.Output), &ans) != nil {
		return d, ans, core.Conflict
	}
	return d, ans, a.verifyAnswer(ctx, db, who, d, ans)
}

// Never concatenate result data into a stored prompt or an approval preview.
// Each consulted source (including indirect dependencies) is checked again.
func (a *App) discussionContext(ctx context.Context, db *gorm.DB, u core.Actor, d AgentRun) (string, error) {
	if d.BoardID == nil || d.Kind != "chat" || len(d.ContextIDs) > 8 {
		return "", core.Denied
	}
	seen := map[int64]bool{}
	var check func(int64, int64) (string, error)
	check = func(id, child int64) (string, error) {
		if id <= 0 || id >= child || len(seen) > 48 {
			return "", core.Denied
		}
		if seen[id] {
			return "", nil
		}
		seen[id] = true
		prior, ans, e := a.boardAnswer(ctx, db, u, *d.BoardID, id)
		if e != nil {
			return "", e
		}
		if prior.Delegation != d.Delegation {
			return "", core.Denied
		}
		for _, other := range prior.ContextIDs {
			if _, e = check(other, prior.ID); e != nil {
				return "", e
			}
		}
		text := ans.Text
		if d.PlanRole == "decision" && ans.Result != nil {
			var plan board
			if err := db.Select("id,planning").Where("id=? AND kind='plan' AND owner_id=? AND share", *d.BoardID, u.ID).First(&plan).Error; err != nil {
				return "", err
			}
			if plan.Planning != nil && slices.ContainsFunc(plan.Planning.Options, func(o planBinding) bool {
				return len(o.Groups) > 0 && o.Task.AgentID == prior.AgentID && o.Task.SkillID == prior.SkillID && o.Task.Question == prior.Question && idValue(o.Task.SourceID) == idValue(prior.SourceID)
			}) {
				text += "\n有权查看的分组行（行号、分组、首项指标） " + drillPreview(*ans.Result)
			}
		}
		if prior.Delegation == "ai:goal:run" {
			var proof goalAttempt
			if err := db.Where("board_id=? AND run_id=? AND state='accepted'", *d.BoardID, id).First(&proof).Error; err != nil {
				return "", err
			}
			if proof.Slot != "" {
				raw := goalJSON(prior.Kind, ans)
				label := "员工结果"
				if proof.ArtifactID != nil {
					var version goalArtifact
					if err := db.Where("id=? AND board_id=? AND step=? AND slot=?", *proof.ArtifactID, proof.BoardID, proof.Step, proof.Slot).First(&version).Error; err != nil {
						return "", err
					}
					if version.RunID != prior.ID {
						if _, _, err := a.boardAnswer(ctx, db, u, proof.BoardID, version.RunID); err != nil {
							return "", err
						}
					}
					raw = []byte(version.Body)
					label = fmt.Sprintf("v%d · %s", version.Version, map[bool]string{true: "人工提交", false: "员工结果"}[version.Origin == "owner"])
				}
				if tokenHash(string(raw)) != proof.Digest || len(raw) > 32000 {
					return "", core.Bad("前序产物已更改或超过上下文上限")
				}
				return prior.AgentName + " · 验收产物 " + proof.Slot + " · " + label + " " + string(raw), nil
			}
		}
		if ans.Evidence != nil {
			for _, h := range ans.Evidence.Items[:min(len(ans.Evidence.Items), 2)] {
				text += "\n" + h.Title + "  " + agent.Clip(h.Content, 300)
			}
		}
		if d.Delegation == "ai:team:run" && d.PlanRole != "" {
			switch prior.PlanRole {
			case "draft":
				return "交付稿 · " + prior.AgentName + "\n" + agent.Clip(text, 1600), nil
			case "review":
				return "独立复核意见 · " + reviewText(text), nil
			case "action":
				label := strings.Split(prior.AgentName, " · ")[0]
				if prior.Kind == "tool" {
					label += "（工具已审批并执行，以下为真实输出摘要）"
				}
				return fmt.Sprintf("已执行 · %s · 运行编号 #%d\n%s", label, prior.ID, agent.Clip(text, 900)), nil
			}
		}
		return prior.AgentName + "  " + agent.Clip(text, 900), nil
	}
	var texts []string
	for _, id := range d.ContextIDs {
		text, e := check(id, d.ID)
		if e != nil {
			return "", e
		}
		if text != "" {
			texts = append(texts, text)
		}
	}
	if e := store.Fresh(db, u); e != nil {
		return "", e
	}
	return strings.Join(texts, "\n"), nil
}
