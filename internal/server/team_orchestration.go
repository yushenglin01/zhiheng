package server

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// Keep the latest revision and feedback alongside up to six specialist results.
// Only references are persisted. The worker reopens and reauthorizes the
// original runs, including their transitive sources, when it builds the prompt.
func crewRefs(steps []workStep) ([]int, int) {
	refs := []int{}
	draft, review := 0, 0
	for i, s := range steps {
		if s.State != "accepted" {
			continue
		}
		switch s.PlanRole {
		case "action":
			refs = append(refs, i+1)
		case "draft":
			draft = i + 1
			review = 0
		case "review":
			review = i + 1
		}
	}
	remaining := crewMaxActions - len(refs)
	if draft != 0 {
		refs = append(refs, draft)
	}
	if review != 0 {
		refs = append(refs, review)
	}
	slices.Sort(refs)
	return refs, remaining
}

func (c crewPolicy) roster() string {
	var roster []obj
	for i, v := range c.Staff[2:] {
		roster = append(roster, obj{"member": i + 1, "name": v.Name, "ability": v.Ability, "duty": v.Duty})
	}
	params := obj{}
	for _, s := range c.Skills {
		switch s.Kind {
		case "web_search":
			params[s.Kind] = "query 单行公开搜索词，limit 为整数 1 到 6"
		case "browser":
			var hosts []string
			size := 0
			for _, h := range s.Hosts {
				if size+len(h) > 320 {
					break
				}
				hosts = append(hosts, h)
				size += len(h) + 1
			}
			params[s.Kind] = "url 为白名单 HTTPS 网址，steps 最多8项，每项含 action (read/click/fill/press/wait)、selector (CSS)、value (仅输入或按键)。只读正文可省略 steps。允许主机 " + strings.Join(hosts, ",")
		case "sandbox":
			params[s.Kind] = "普通脚本用 language (python 或 sh)、code (完整代码)，stdin 为可选字符串，每字段限2000字。无网络、无宿主文件，打印简短结果。"
		}
	}
	return core.JSON(obj{"members": roster, "argumentsByAbility": params})
}

func (a *App) crewControlStep(tx *gorm.DB, u core.Actor, b *board, role, repair string) error {
	p := b.Planning
	c := p.Crew
	member := c.Staff[0]
	refs, remaining := crewRefs(b.Steps)
	var title, q string
	switch role {
	case "staff":
		var abilities []string
		for _, skill := range c.Skills {
			abilities = append(abilities, skill.Kind)
		}
		title = "根据目标组建团队"
		q = "请设计必要岗位。可用 ability 为 " + strings.Join(abilities, "、") + "。chat 负责写作和分析，web_search 用于公开搜索，browser 用于阅读获准网页，sandbox 运行隔离脚本。"
	case "dispatch":
		title = fmt.Sprintf("第 %d 轮 · 判断并分派", p.Round+1)
		q = fmt.Sprintf("还可派发 %d 项。已经执行的工作见协作材料。%s", remaining, c.roster())
	case "draft":
		title = fmt.Sprintf("交付稿 · 第 %d 版", c.Revisions+1)
		q = "汇总已核实的工作，直接提交符合目标的完整成品。"
	case "review":
		member = c.Staff[1]
		title = fmt.Sprintf("独立复核 · 第 %d 版", c.Revisions+1)
		q = "核验最新交付稿。把不符合原始任务的内容退回主管修订。"
	default:
		return core.Conflict
	}
	if repair != "" {
		q += " 上一提案未通过校验，请重新生成。原因：" + repair
	}
	if len(b.Steps) >= 48 || p.Decisions >= 18 {
		return core.Bad("达到本次协作的决策上限，已停止派工，请取消后缩小目标重新创建")
	}
	s := workStep{PlanRole: role, Round: p.Round + 1, State: "waiting", Task: workOrder{
		AgentID: member.AgentID, SkillID: member.SkillID, Needs: refs, Consult: len(refs) > 0, Title: title, Question: q,
	}}
	if err := s.Task.valid(len(b.Steps)); err != nil {
		return err
	}
	if _, err := a.stageAssignment(tx, u, b, &s); err != nil {
		return err
	}
	b.Steps = append(b.Steps, s)
	p.Phase = role
	p.Decisions++
	b.record(len(b.Steps), s.Agent, role, title)
	return nil
}

func (a *App) hireCrew(tx *gorm.DB, u core.Actor, b *board, r recruitment) error {
	var t team
	if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, idValue(b.TeamID)).Error; e != nil {
		return e
	}
	c := b.Planning.Crew
	if len(c.Staff) != 2 || len(t.Config.Members) != 2 || t.Revision != b.TeamRevision || !t.Config.Enabled || t.Archived || !canFormCrew(u) {
		return core.Conflict
	}
	code := crewCode(u, b.PublicKey)
	for _, m := range r.Members {
		if e := a.recruit(tx, u, b.RequestID, code, c, m); e != nil {
			return e
		}
	}
	t.Config.Name = r.Name + " · " + code
	if e := saveCrew(tx, u, b.RequestID, &t, c); e != nil {
		return e
	}
	b.TeamRevision, b.Title = t.Revision, t.Config.Name
	b.record(0, c.Staff[0].Name, "staffed", fmt.Sprintf("已组建 %s，共 %d 人", b.Title, len(c.Staff)))
	return a.crewControlStep(tx, u, b, "dispatch", "")
}

func duplicateCrewTask(steps []workStep, v workOrder) bool {
	for _, s := range steps {
		if s.PlanRole != "action" || s.Task.SkillID != v.SkillID {
			continue
		}
		if len(v.Arguments) > 0 {
			if core.JSON(v.Arguments) == core.JSON(s.Task.Arguments) {
				return true
			}
		} else if s.Task.AgentID == v.AgentID && s.Task.Question == v.Question && slices.Equal(s.Task.Needs, v.Needs) {
			return true
		}
	}
	return false
}

func (a *App) crewBatch(tx *gorm.DB, u core.Actor, b *board, d crewDecision) error {
	p := b.Planning
	refs, remaining := crewRefs(b.Steps)
	orders, e := d.orders(p.Crew, refs, remaining)
	if e != nil {
		return e
	}
	if d.Finish {
		return a.crewControlStep(tx, u, b, "draft", "")
	}
	if len(b.Steps)+len(orders) > 48 {
		return core.Bad("本批超出步骤上限")
	}
	// Validate the complete batch before publishing any of it.
	steps := slices.Clone(b.Steps)
	usingProject := false
	for _, v := range orders {
		if e := p.Crew.scopeOrder(&v); e != nil {
			return e
		}
		if _, ok := v.Arguments["project"]; ok {
			if usingProject {
				return core.Bad("同一项目的读取与写入需分轮执行")
			}
			usingProject = true
		}
		if duplicateCrewTask(steps, v) {
			return core.Bad("请使用已有结果，不得重复派发相同任务或工具参数")
		}
		if err := v.valid(len(b.Steps)); err != nil {
			return err
		}
		s := workStep{Task: v, PlanRole: "action", Round: p.Round + 1, State: "waiting"}
		if _, err := a.stageAssignment(tx, u, b, &s); err != nil {
			return err
		}
		steps = append(steps, s)
	}
	b.Steps = steps
	p.Round++
	p.Phase = "observe"
	b.record(0, p.Crew.Staff[0].Name, "delegate", fmt.Sprintf("第 %d 轮派发 %d 项，依据此前 %d 项执行结果", p.Round, len(orders), crewMaxActions-remaining))
	return nil
}

// Called under the board lock. All model and external calls remain ordinary
// queued jobs, outside this transaction. Approval denial and failed jobs stop
// here exactly like a manual board; the model cannot ask a different tool to
// evade an explicit refusal.
func (a *App) advanceCrew(tx *gorm.DB, u core.Actor, b *board) (bool, error) {
	p := b.Planning
	if p.Phase == "finished" || slices.ContainsFunc(b.Steps, func(s workStep) bool { return s.State != "accepted" }) {
		return false, nil
	}
	if len(b.Steps) == 0 {
		return false, core.Conflict
	}
	last := b.Steps[len(b.Steps)-1]
	if p.Phase == "staff" {
		// Management API calls take this lock before the board row. Don't
		// wait in the opposite order if an operator is cancelling the run.
		var locked bool
		if err := tx.Raw("SELECT pg_try_advisory_xact_lock(716338111)").Scan(&locked).Error; err != nil {
			return false, err
		}
		if !locked {
			// The reconciler will poll again without submitting a second decision.
			return false, nil
		}
		if e := store.Fresh(tx, u); e != nil {
			return false, e
		}
	}
	// Roll back both the in-memory board and all new employees if even one
	// proposed assignment, provider stamp or tool argument fails validation.
	candidate := *b
	policy := *p
	members := *p.Crew
	members.Staff = slices.Clone(members.Staff)
	policy.Crew = &members
	candidate.Planning = &policy
	candidate.Journal = slices.Clone(b.Journal)
	candidate.Steps = slices.Clone(b.Steps)
	e := tx.Transaction(func(save *gorm.DB) error {
		return a.nextCrewPhase(save, u, &candidate, last)
	})
	if e == nil {
		policy.Repairs = 0
		*b = candidate
		return true, nil
	}
	if !businessFailure(e) {
		return false, e
	}
	status, msg := core.Public(e)
	if status == 400 && crewControl(last.PlanRole) && p.Repairs < 1 && p.Decisions < 18 {
		p.Repairs++
		b.record(len(b.Steps), "系统", "invalid", msg)
		if err := a.crewControlStep(tx, u, b, last.PlanRole, msg); err == nil {
			return true, nil
		} else if !businessFailure(err) {
			return false, err
		} else {
			_, msg = core.Public(err)
		}
	}
	b.State = "paused"
	b.Issue = msg
	b.record(len(b.Steps), "系统", "paused", msg)
	return true, nil
}

func (a *App) nextCrewPhase(tx *gorm.DB, u core.Actor, b *board, last workStep) error {
	p := b.Planning
	c := p.Crew
	_, remaining := crewRefs(b.Steps)
	switch p.Phase {
	case "observe":
		if e := c.followProject(tx, u, b); e != nil {
			return e
		}
		if remaining == 0 {
			return a.crewControlStep(tx, u, b, "draft", "")
		}
		return a.crewControlStep(tx, u, b, "dispatch", "")
	case "draft":
		return a.crewControlStep(tx, u, b, "review", "")
	}
	if !crewControl(last.PlanRole) || p.Phase != last.PlanRole {
		return core.Conflict
	}
	var d AgentRun
	if err := tx.Where("board_id=? AND agent_id=? AND plan_role=? AND state='succeeded'", b.ID, last.Task.AgentID, p.Phase).First(&d, last.JobID).Error; err != nil {
		return err
	}
	cfg, _, err := a.authorizeRun(tx, u, d)
	if err != nil {
		return err
	}
	if !c.matches(cfg) || d.Delegation != b.code() || d.Kind != "chat" {
		return core.Denied
	}
	var answer aiAnswer
	if json.Unmarshal([]byte(d.Output), &answer) != nil {
		return core.Conflict
	}
	switch p.Phase {
	case "staff":
		var r recruitment
		if !crewJSON(answer.Text, &r) || !r.valid(c) {
			return core.Bad("组队提案需为 JSON，限 1 至 5 个不重名的授权岗位，名称限中文短语，职责限 100 字")
		}
		return a.hireCrew(tx, u, b, r)
	case "dispatch":
		var decision crewDecision
		if !crewJSON(answer.Text, &decision) {
			return core.Bad("派工提案应为单个合法 JSON 对象，使用 tasks 或 finish")
		}
		return a.crewBatch(tx, u, b, decision)
	case "review":
		var v crewReview
		if !crewJSON(answer.Text, &v) || v.Pass == nil || !core.Text(v.Feedback, 240) {
			return core.Bad("复核结论须包含布尔值 pass 和 240 字内的单行反馈 feedback")
		}
		if *v.Pass {
			i := slices.IndexFunc(last.Task.Needs, func(n int) bool { return n > 0 && n < len(b.Steps) && b.Steps[n-1].PlanRole == "draft" })
			if i < 0 {
				return core.Conflict
			}
			c.Delivery = last.Task.Needs[i]
			p.Phase = "finished"
			b.record(c.Delivery, last.Agent, "deliver", "独立复核通过，已提交交付稿")
			return nil
		}
		if c.Revisions >= 2 {
			return core.Fail(409, "两次修订后仍未通过独立复核，已暂停。请查看反馈，调整目标后重新发起")
		}
		c.Revisions++
		b.record(len(b.Steps), last.Agent, "returned", "复核未通过，已退回主管重新分派或修订")
		if remaining > 0 {
			return a.crewControlStep(tx, u, b, "dispatch", "")
		}
		return a.crewControlStep(tx, u, b, "draft", "")
	}
	return core.Conflict
}
