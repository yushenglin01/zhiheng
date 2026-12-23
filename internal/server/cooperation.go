package server

import (
	"fmt"
	"gorm.io/gorm"
	"slices"
	"strconv"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// Linking a plan to a conversation never sends the answer, the thread's
// attachments or its model context to any of the delegates.
func (a *App) attachBoard(tx *gorm.DB, u core.Actor, b *board) error {
	if b.ParentRunID == nil {
		return nil
	}
	if *b.ParentRunID <= 0 {
		return core.Bad("无效的来源会话")
	}
	var d AgentRun
	if err := tx.Where("id=? AND user_id=? AND user_revision=? AND state='succeeded' AND NOT hidden AND thread_id IS NOT NULL AND board_id IS NULL AND flow_run_id IS NULL AND embed_id IS NULL AND token_id IS NULL AND delegation=''", *b.ParentRunID, u.ID, u.Revision).First(&d).Error; err != nil {
		return err
	}
	t, err := a.getThread(tx, u, *d.ThreadID, true)
	if err != nil {
		return err
	}
	if t.State != "open" || t.AgentID != d.AgentID || !agentAllowed(u, d.AgentID, b.code()) {
		return core.Denied
	}
	if _, _, err = a.authorizeRun(tx, u, d); err != nil {
		return err
	}
	b.ParentAgentID = &d.AgentID
	b.record(0, u.Name, "linked", fmt.Sprintf("来自会话运行 #%d，仅派发经确认的任务说明", d.ID))
	return nil
}

func (b board) participants() []int64 {
	ids := []int64{}
	add := func(id int64) {
		if id > 0 && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	add(idValue(b.ParentAgentID))
	for _, s := range b.Steps {
		add(s.Task.AgentID)
	}
	if p := b.Planning; p != nil {
		for _, o := range p.Options {
			add(o.Task.AgentID)
		}
		if p.Lead != nil {
			add(p.Lead.AgentID)
		}
	}
	return ids
}
func progressRow(b board) obj {
	done := 0
	pending := []obj{}
	for i, s := range b.Steps {
		if s.State == "accepted" {
			done++
			continue
		}
		if s.State == "waiting" && !b.ready(s.Task) {
			continue
		}
		pending = append(pending, obj{"step": i + 1, "agent": s.Agent, "agentId": s.Task.AgentID, "state": s.State})
	}
	return obj{"id": b.ID, "kind": b.Kind, "state": b.State, "updatedAt": b.UpdatedAt, "createdAt": b.CreatedAt, "done": done, "total": len(b.Steps), "pending": pending, "revision": b.Revision}
}
func (a *App) employeeBoards(r *request) (any, error) {
	id := r.ID()
	if !agentAllowed(r.Actor, id, "ai:agent:run") {
		return nil, core.Denied
	}
	q := r.DB.Where("owner_id=? AND owner_revision=?", r.Actor.ID, r.Actor.Revision)
	if s := r.Query("threadId"); s != "" {
		tid, err := strconv.ParseInt(s, 10, 64)
		if err != nil || tid < 1 {
			return nil, core.Bad("无效会话编号")
		}
		t, err := a.getThread(r.DB, r.Actor, tid, false)
		if err != nil {
			return nil, err
		}
		if t.AgentID != id || t.State != "open" {
			return nil, core.Denied
		}
		q = q.Where("parent_agent_id=? AND parent_run_id IN (SELECT id FROM ai_runs WHERE thread_id=? AND NOT hidden AND user_id=? AND user_revision=?)", id, tid, r.Actor.ID, r.Actor.Revision)
	} else {
		needle := core.JSON([]obj{{"task": obj{"agentId": id}}})
		q = q.Where("(parent_agent_id=? OR steps @> ?::jsonb OR planning->'options' @> ?::jsonb OR planning->'lead' @> ?::jsonb)", id, needle, needle, core.JSON(obj{"agentId": id}))
	}
	var rows []board
	if err := q.Order("updated_at DESC,id DESC").Limit(100).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := []obj{}
	for _, b := range rows {
		if !b.allows(r.Actor) || !r.Actor.Can("ai:"+b.Kind+":view") {
			continue
		}
		item := progressRow(b)
		item["parentRunId"] = b.ParentRunID
		item["title"] = b.Title
		out = append(out, item)
	}
	return out, store.Fresh(r.DB, r.Actor)
}

// The complete set of employees and the owner's department must fit a
// single grant. An allowlist on the account always narrows that grant.
func canInspectBoard(u core.Actor, b board, dept, role string) bool {
	const code = "ai:plan:inspect"
	if !u.Can(code) || role == "admin" && !u.Admin() && b.OwnerID != u.ID {
		return false
	}
	ids := b.participants()
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		if u.Access.Limits.Agents != nil && !slices.Contains(u.Access.Limits.Agents, id) {
			return false
		}
	}
	for _, g := range u.Access.Grants {
		if !g.Has(code) {
			continue
		}
		scope := g.Scope == "all" || g.Scope == "self" && b.OwnerID == u.ID || g.Scope == "department" && dept == u.Dept || (g.Scope == "tree" || g.Scope == "selected") && slices.Contains(g.Departments, dept)
		if scope && (g.Agents == nil || !slices.ContainsFunc(ids, func(id int64) bool { return !slices.Contains(g.Agents, id) })) {
			return true
		}
	}
	return false
}
func (a *App) spaceBoards(r *request) (any, error) {
	// Each schema is already scoped to the current workspace. Do not expose
	// titles, prompts, approval reasons, errors, arguments or answer bodies.
	q := r.DB.Select("id,owner_id,owner_revision,parent_agent_id,state,kind,steps,planning,created_at,updated_at,revision")
	if s := r.Query("before"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if n < 1 || err != nil {
			return nil, core.Bad("分页参数无效")
		}
		q = q.Where("id<?", n)
	}
	var rows []board
	if err := q.Order("id DESC").Limit(201).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, b := range rows {
		ids = append(ids, b.OwnerID)
	}
	var users []struct {
		ID   int64
		Dept string
		Role string
	}
	if len(ids) > 0 {
		if err := r.DB.Table("users").Select("id,dept,role").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
	}
	out := []obj{}
	var next int64
	if len(rows) > 200 {
		rows = rows[:200]
		next = rows[199].ID
	}
	for _, b := range rows {
		i := slices.IndexFunc(users, func(x struct {
			ID   int64
			Dept string
			Role string
		}) bool {
			return x.ID == b.OwnerID
		})
		if i < 0 || !canInspectBoard(r.Actor, b, users[i].Dept, users[i].Role) {
			continue
		}
		item := progressRow(b)
		item["mine"] = r.Actor.ID == b.OwnerID && r.Actor.Revision == b.OwnerRevision && b.allows(r.Actor) && r.Actor.Can("ai:"+b.Kind+":view")
		out = append(out, item)
	}
	if err := r.Audit(r.DB, "ai.plan.inspect", fmt.Sprintf("%d", len(out))); err != nil {
		return nil, err
	}
	return obj{"items": out, "next": next}, store.Fresh(r.DB, r.Actor)
}

func (a *App) interveneStep(tx *gorm.DB, u core.Actor, b *board, p intervention, s *workStep, stopped *[]int64) error {
	if s == nil || (b.Kind != "plan" && b.Kind != "team") || p.Message == "" {
		return core.Bad("请选择任务并填写处理原因")
	}
	if b.Kind == "team" {
		if _, err := activeTeam(tx, u, idValue(b.TeamID), b.TeamRevision); err != nil {
			return err
		}
	}
	switch p.Action {
	case "stop":
		if !agentAllowed(u, s.Task.AgentID, "ai:run:cancel") {
			return core.Denied
		}
		if !slices.Contains([]string{"waiting", "pending", "queued", "running"}, s.State) {
			return core.Conflict
		}
		if s.JobID != 0 {
			result := tx.Model(&AgentRun{}).Where("board_id=? AND id=? AND agent_id=? AND user_id=? AND user_revision=? AND state IN ('pending','queued','running')", b.ID, s.JobID, s.Task.AgentID, u.ID, u.Revision).Updates(obj{"state": "cancelled", "detail": "发起人中断本步骤", "ended_at": time.Now()})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return core.Conflict
			}
			*stopped = append(*stopped, s.JobID)
		}
		s.State = "blocked"
		s.Issue = "已单独中断，可重试或取消整项任务"
	case "feedback":
		if b.Kind != "team" || s.State != "waiting" || s.JobID != 0 || s.Kind != "chat" {
			return core.Conflict
		}
		if _, err := a.stageAssignment(tx, u, b, s); err != nil {
			return err
		}
		s.Feedback = p.Message
		s.Stamp = ""
		if _, err := a.stageAssignment(tx, u, b, s); err != nil {
			return err
		}
	case "reply":
		if b.Kind != "team" || b.State != "completed" || s.State != "accepted" || s.Kind != "chat" || !b.Share {
			return core.Conflict
		}
		task := workOrder{AgentID: s.Task.AgentID, SkillID: s.Task.SkillID, Question: p.Message, Title: fmt.Sprintf("追问第 %d 项", p.Step), Needs: []int{p.Step}, Consult: true}
		if err := a.addSteps(tx, u, b, []workOrder{task}); err != nil {
			return err
		}
		b.State = "working"
	default:
		return core.Bad("无效的子任务操作")
	}
	return nil
}
func (a *App) memberHistory(r *request) (any, error) {
	step, e := strconv.Atoi(r.Query("step"))
	if e != nil || step < 1 {
		return nil, core.Bad("请选择团队任务")
	}
	var b board
	if err := ownBoards(r.DB, r.Actor, "team").First(&b, r.ID()).Error; err != nil {
		return nil, err
	}
	if !b.allows(r.Actor) || step > len(b.Steps) {
		return nil, core.Denied
	}
	s := b.Steps[step-1]
	ids := slices.Clone(s.Past)
	if s.JobID != 0 {
		ids = append(ids, s.JobID)
	}
	out := []obj{}
	for _, id := range ids {
		var d AgentRun
		if err := r.DB.Where("id=? AND board_id=? AND user_id=? AND user_revision=? AND delegation=?", id, b.ID, r.Actor.ID, r.Actor.Revision, b.code()).First(&d).Error; err != nil {
			return nil, err
		}
		if _, _, err := a.authorizeRun(r.DB, r.Actor, d); err != nil {
			return nil, err
		}
		item := obj{"id": id, "agent": d.AgentName, "question": d.Question, "state": d.State, "kind": d.Kind, "tool": d.ToolName, "reviewedAt": d.ReviewedAt, "reuseId": d.ReuseID, "createdAt": d.CreatedAt, "endedAt": d.EndedAt}
		if d.State == "succeeded" {
			_, ans, err := a.boardAnswer(r.Ctx(), r.DB, r.Actor, b.ID, id)
			if err != nil {
				return nil, err
			}
			if len(d.ContextIDs) > 0 {
				if _, err = a.discussionContext(r.Ctx(), r.DB, r.Actor, d); err != nil {
					return nil, err
				}
			}
			item["answer"] = ans
		}
		out = append(out, item)
	}
	if err := r.Audit(r.DB, "ai.team.member.read", fmt.Sprintf("#%d · %d", b.ID, step)); err != nil {
		return nil, err
	}
	return obj{"step": step, "attempts": out}, store.Fresh(r.DB, r.Actor)
}
