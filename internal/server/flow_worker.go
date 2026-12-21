package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"log/slog"
	"slices"
	"time"

	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/workflow"
)

type flowStep struct {
	WaitUntil *time.Time `json:"waitUntil,omitempty"`
	State     string     `json:"state"`
	Branch    string     `json:"branch,omitempty"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
}
type flowRun struct {
	Arguments        string              `json:"-"`
	ID               int64               `json:"id"`
	FlowID           int64               `json:"flowId"`
	Version          int64               `json:"version"`
	OwnerID          int64               `json:"-"`
	UserRevision     int64               `json:"-"`
	OriginID         *int64              `json:"-"`
	Title            string              `json:"title"`
	RunKey           string              `json:"-"`
	TriggerKind      string              `json:"trigger"`
	State            string              `json:"state"`
	Progress         map[string]flowStep `gorm:"serializer:json" json:"progress"`
	Detail           string              `json:"detail,omitempty"`
	ReviewBy         *int64              `json:"-"`
	ReviewerRevision *int64              `json:"-"`
	ReviewedAt       *time.Time          `json:"reviewedAt,omitempty"`
	Reason           string              `json:"reason,omitempty"`
	RequestID        string              `json:"requestId"`
	NextCheck        *time.Time          `json:"-"`
	EndedAt          *time.Time          `json:"endedAt,omitempty"`
	CreatedAt        time.Time           `json:"createdAt"`
	UpdatedAt        time.Time           `json:"updatedAt"`
}

func (flowRun) TableName() string { return "ai_flow_runs" }

func createFlowRun(tx *gorm.DB, u core.Actor, v publication, origin *int64, jobs []AgentRun, kind, key, rid string, out *flowRun) error {
	if e := tx.Exec("SELECT pg_advisory_xact_lock(716338110,?)", int32(u.ID)).Error; e != nil {
		return e
	}
	var count int64
	if e := tx.Model(&AgentRun{}).Where("user_id=? AND state IN ('pending','queued','running')", u.ID).Count(&count).Error; e != nil {
		return e
	}
	if count+int64(len(jobs)) > 20 {
		return core.Fail(429, "待处理的任务已达到用户上限")
	}
	now := time.Now()
	x := flowRun{Arguments: core.JSON(v.parameters), FlowID: v.FlowID, Version: v.Version, OwnerID: u.ID, UserRevision: u.Revision, OriginID: origin, Title: v.Spec.Name, State: "queued", Progress: map[string]flowStep{}, TriggerKind: kind, RunKey: key, RequestID: rid, NextCheck: &now}
	for _, n := range v.Spec.Nodes {
		x.Progress[n.Key] = flowStep{State: "waiting"}
	}
	if e := tx.Create(&x).Error; e != nil {
		return e
	}
	for i := range jobs {
		jobs[i].PublicKey = "workflow:" + rand.Text()
		jobs[i].RequestID = rid
		jobs[i].FlowRunID = &x.ID
	}
	if e := tx.Create(&jobs).Error; e != nil {
		return e
	}
	*out = x
	return store.Audit(tx, u, "ai.flow.start", fmt.Sprintf("#%d v%d · %s · #%d", v.FlowID, v.Version, kind, x.ID), "success", rid)
}

func (a *App) flowLoop(ctx context.Context) {
	tick := time.NewTicker(550 * time.Millisecond)
	defer tick.Stop()
	var next time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if !a.ready.Load() {
				continue
			}
			if !next.After(now) {
				next = now.Add(5 * time.Second)
				if e := a.scheduleFlow(ctx, now); e != nil && ctx.Err() == nil {
					slog.Warn("workflow schedule", "type", fmt.Sprintf("%T", e))
				}
			}
			for i := 0; i < 8 && ctx.Err() == nil; i++ {
				more, e := a.workFlow(ctx)
				if e != nil && ctx.Err() == nil {
					slog.Warn("workflow queue", "type", fmt.Sprintf("%T", e))
				}
				if !more || e != nil {
					break
				}
			}
		}
	}
}

func (a *App) scheduleFlow(ctx context.Context, now time.Time) error {
	return a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var f flow
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("enabled AND next_at<=?", now).Order("next_at,id").Take(&f).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		v, e := published(tx, f.ID, f.Version)
		if e != nil {
			return e
		}
		next, e := v.Spec.Schedule.Next(now)
		if e != nil {
			return e
		}
		var out flowRun
		rid := rand.Text()
		// One missed occurrence is coalesced on start. Occurrence identity and
		// cursor advancement commit together, including after process restarts.
		key := fmt.Sprintf("%d-%d", f.Version, f.NextAt.Unix())
		e = tx.Transaction(func(t *gorm.DB) error { return a.submitFlow(t, f, "schedule", key, rid, &out) })
		if e != nil {
			if !businessFailure(e) {
				return e
			}
			issue := "自动执行未获授权，或任务达到上限，请检查并重新发布"
			if err := store.Audit(tx, core.Actor{ID: f.OwnerID, Name: "定时工作流"}, "ai.flow.schedule", fmt.Sprint(f.ID), "denied", rid); err != nil {
				return err
			}
			return tx.Model(&f).Updates(obj{"enabled": false, "hook_hash": "", "issue": issue, "next_at": nil, "revision": f.Revision + 1}).Error
		}
		return tx.Model(&f).Updates(obj{"next_at": next, "issue": ""}).Error
	})
}
func businessFailure(e error) bool {
	s, _ := core.Public(e)
	return s < 500 || errors.Is(e, gorm.ErrRecordNotFound)
}

type flowContext struct {
	Version publication
	Owner   core.Actor // publisher
	User    core.Actor // execution subject
	Parent  flowRun
}

func mayReview(u, owner core.Actor, v publication) bool {
	if u.ID == owner.ID || !u.Can("ai:flow:review") || !u.Admin() && (u.Dept != owner.Dept || owner.Admin()) {
		return false
	}
	for _, n := range v.Spec.Nodes {
		if (n.Kind == "agent" || n.Kind == "write_memory") && !agentAllowed(u, n.AgentID, "ai:flow:review") {
			return false
		}
	}
	return true
}
func flowContextFor(tx *gorm.DB, x flowRun, active bool) (flowContext, error) {
	var c flowContext
	var f flow
	if e := tx.First(&f, x.FlowID).Error; e != nil {
		return c, e
	}
	if active && (!f.Enabled || f.Version != x.Version || x.NextCheck == nil) {
		return c, core.Conflict
	}
	v, e := published(tx, x.FlowID, x.Version)
	if e != nil {
		return c, e
	}
	if json.Unmarshal([]byte(x.Arguments), &v.parameters) != nil {
		return c, core.Conflict
	}
	if _, e := v.Spec.Bind(v.parameters); e != nil {
		return c, core.Conflict
	}
	c.Version = v
	c.Owner, e = flowUser(tx, f.OwnerID, v.UserRevision)
	if e != nil {
		return c, e
	}
	if e := flowActions(c.Owner, v.Spec, "run"); e != nil {
		return c, e
	}
	c.User = c.Owner
	if x.OriginID == nil {
		c.Parent = x
	} else {
		if e := tx.Where("flow_id=? AND version=? AND origin_id IS NULL", f.ID, x.Version).First(&c.Parent, *x.OriginID).Error; e != nil {
			return c, e
		}
		if c.Parent.ReviewBy == nil || active && c.Parent.State != "delivering" || !active && c.Parent.State != "succeeded" {
			return c, core.Denied
		}
		if v.Recipients[x.OwnerID] != x.UserRevision || x.UserRevision <= 0 {
			return c, core.Denied
		}
		c.User, e = flowUser(tx, x.OwnerID, x.UserRevision)
		if e != nil {
			return c, e
		}
		if !maySendTo(c.Owner, c.User) {
			return c, core.Denied
		}
	}
	if c.Parent.OwnerID != c.Owner.ID || c.Parent.UserRevision != c.Owner.Revision || c.User.ID != x.OwnerID || c.User.Revision != x.UserRevision {
		return c, core.Denied
	}
	if c.Parent.ReviewBy != nil {
		if c.Parent.ReviewerRevision == nil {
			return c, core.Denied
		}
		reviewer, e := flowUser(tx, *c.Parent.ReviewBy, *c.Parent.ReviewerRevision)
		if e != nil {
			return c, e
		}
		if !mayReview(reviewer, c.Owner, v) {
			return c, core.Denied
		}
	}
	return c, nil
}
func (a *App) validFlowJob(db *gorm.DB, d AgentRun) error {
	var run flowRun
	if e := db.First(&run, *d.FlowRunID).Error; e != nil {
		return e
	}
	if run.OwnerID != d.UserID || run.State != "running" || run.Progress[d.FlowStep].State != "running" || d.FlowReceive != (run.OriginID != nil) {
		return core.Denied
	}
	c, e := flowContextFor(db, run, true)
	if e != nil {
		return e
	}
	if !c.Version.validTask(d) {
		return core.Denied
	}
	return nil
}

func (a *App) workFlow(ctx context.Context) (bool, error) {
	var x flowRun
	var stopped []int64
	err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("next_check <= now()").Order("next_check,id").Take(&x).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		if time.Since(x.CreatedAt) >= 24*time.Hour {
			return endFlow(tx, &x, "expired", "超过 24 小时未完成", &stopped)
		}
		c, e := flowContextFor(tx, x, true)
		if e != nil {
			if !businessFailure(e) {
				return e
			}
			return endFlow(tx, &x, "denied", "发布版本、账号或授权已变更", &stopped)
		}
		if x.State == "review" {
			return tx.Model(&x).UpdateColumn("next_check", time.Now().Add(10*time.Second)).Error
		}
		return a.advanceFlow(tx, &x, c, &stopped)
	})
	if err == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return x.ID != 0, err
}

func flowTasks(tx *gorm.DB, x flowRun) (map[string]AgentRun, error) {
	var jobs []AgentRun
	if e := tx.Where("flow_run_id=?", x.ID).Order("id").Find(&jobs).Error; e != nil {
		return nil, e
	}
	out := map[string]AgentRun{}
	for _, job := range jobs {
		out[job.FlowStep] = job
	}
	return out, nil
}

func (a *App) checkTasks(tx *gorm.DB, c flowContext, jobs map[string]AgentRun) error {
	for _, n := range c.Version.Spec.Nodes {
		if n.Kind != "agent" {
			continue
		}
		d, ok := jobs[n.Key]
		if !ok || !c.Version.validTask(d) {
			return core.Denied
		}
		if _, _, e := a.authorizeRun(tx, c.User, d); e != nil {
			return e
		}
	}
	return nil
}

// One small database transition per tick. All ready roots are released in
// the same transaction, then handled by the bounded employee consumers.
func (a *App) advanceFlow(tx *gorm.DB, x *flowRun, c flowContext, stopped *[]int64) error {
	jobs, e := flowTasks(tx, *x)
	if e != nil {
		return e
	}
	if e := a.checkTasks(tx, c, jobs); e != nil {
		if !businessFailure(e) {
			return e
		}
		return endFlow(tx, x, "denied", "员工、技能、授权或数据版本已更新", stopped)
	}
	v := c.Version
	now := time.Now()
	next := now.Add(650 * time.Millisecond)
	x.NextCheck = &next
	x.State = "running"
	deps := map[string]workflow.Progress{}
	for k, step := range x.Progress {
		deps[k] = workflow.Progress{State: step.State, Branch: step.Branch}
	}
	for _, n := range v.Spec.Nodes {
		p := x.Progress[n.Key]
		if p.State == "succeeded" || p.State == "skipped" {
			continue
		}
		ready, skip := n.Ready(deps)
		if !ready {
			continue
		}
		if p.StartedAt == nil {
			p.StartedAt = &now
		}
		d := jobs[n.Key]
		if skip {
			if d.ID > 0 {
				if e := tx.Model(&d).Where("flow_wait AND state='queued'").Updates(obj{"state": "cancelled", "detail": "条件分支已跳过", "ended_at": now}).Error; e != nil {
					return e
				}
			}
			p.State = "skipped"
		} else {
			switch n.Kind {
			case "agent":
				if d.FlowWait && d.State == "queued" {
					changes := obj{"flow_wait": false, "phase": "等待执行"}
					if n.Follow {
						prior := jobs[n.Needs[0]]
						if prior.State != "succeeded" {
							return endFlow(tx, x, "failed", "连续任务缺少有效的上游结果", stopped)
						}
						changes["previous_id"] = prior.ID
					}
					result := tx.Model(&d).Where("flow_wait AND state='queued'").Updates(changes)
					if result.Error != nil {
						return result.Error
					}
					if result.RowsAffected != 1 {
						return core.Conflict
					}
				}
				switch d.State {
				case "queued", "running":
					p.State = "running"
				case "succeeded":
					p.State = "succeeded"
				default:
					p.State = "failed"
					p.EndedAt = &now
					x.Progress[n.Key] = p
					return endFlow(tx, x, "failed", n.Name+" 未完成，请检查任务和当前权限", stopped)
				}
			case "gate":
				var answer aiAnswer
				if json.Unmarshal([]byte(jobs[n.Needs[0]].Output), &answer) != nil || answer.Result == nil {
					return endFlow(tx, x, "failed", "条件未获得问数结果", stopped)
				}
				branch, err := n.Decide(answer.Result.Total)
				if err != nil {
					return endFlow(tx, x, "failed", err.Error(), stopped)
				}
				p.State = "succeeded"
				p.Branch = branch
			case "condition", "compose":
				env, e := computeFlow(v.Spec, *x, v.parameters, jobs)
				if e != nil {
					return endFlow(tx, x, "failed", "前置步骤没有可用结果", stopped)
				}
				if n.Kind == "condition" {
					ok, e := env.Condition(n)
					if e != nil {
						return endFlow(tx, x, "failed", "表达式无法计算，请核对上游指标或参数", stopped)
					}
					p.Branch = "no"
					if ok {
						p.Branch = "yes"
					}
				} else if _, e := env.Compose(n); e != nil {
					return endFlow(tx, x, "failed", "组合模板缺少可用的上游结果或生成格式无效", stopped)
				}
				p.State = "succeeded"
			case "delay":
				until := p.StartedAt.Add(time.Duration(n.Delay) * time.Second)
				p.WaitUntil = &until
				if now.Before(until) {
					p.State = "running"
				} else {
					p.State = "succeeded"
				}
			case "write_memory", "merge":
				p.State = "succeeded"
			case "approval":
				if x.OriginID == nil && x.ReviewBy == nil {
					p.State = "review"
					x.State = "review"
					if e := a.queueChannelFlow(tx, *x, c, true); e != nil {
						return e
					}
					next = now.Add(10 * time.Second)
				} else {
					p.State = "succeeded"
				}
			case "delivery":
				if x.OriginID != nil {
					p.State = "succeeded"
					break
				}
				if x.ReviewBy == nil {
					return endFlow(tx, x, "denied", "缺少有效审批", stopped)
				}
				if p.State == "waiting" {
					// Roll back every receipt if preflight for even one recipient fails.
					err := tx.Transaction(func(t *gorm.DB) error { return a.deliverFlow(t, *x, c, jobs) })
					if err != nil {
						if !businessFailure(err) {
							return err
						}
						p.State = "failed"
						p.EndedAt = &now
						x.Progress[n.Key] = p
						return endFlow(tx, x, "denied", "收件人授权或数据版本已更改，未投递", stopped)
					}
					p.State = "running"
					x.State = "delivering"
				} else {
					var children []flowRun
					if e := tx.Where("origin_id=?", x.ID).Find(&children).Error; e != nil {
						return e
					}
					if len(children) != len(v.Spec.Recipients) {
						return endFlow(tx, x, "failed", "投递清单不完整", stopped)
					}
					p.State = "succeeded"
					for _, child := range children {
						if child.State != "succeeded" && child.NextCheck == nil {
							return endFlow(tx, x, "failed", "收件人重算未全部成功，本批结果不可见", stopped)
						}
						if child.NextCheck != nil {
							p.State = "running"
							x.State = "delivering"
						}
					}
				}
			default:
				return core.Denied
			}
		}
		if p.State == "succeeded" || p.State == "skipped" {
			p.EndedAt = &now
		}
		x.Progress[n.Key] = p
		deps[n.Key] = workflow.Progress{State: p.State, Branch: p.Branch}
	}
	for _, step := range x.Progress {
		if step.State != "succeeded" && step.State != "skipped" {
			return tx.Save(x).Error
		}
	}
	if e := writeJournal(tx, c, *x); e != nil {
		return e
	}
	if x.OriginID == nil {
		if e := a.queueChannelFlow(tx, *x, c, false); e != nil {
			return e
		}
	}
	return endFlow(tx, x, "succeeded", "", stopped)
}
func (a *App) deliverFlow(tx *gorm.DB, x flowRun, c flowContext, original map[string]AgentRun) error {
	ids := slices.Clone(c.Version.Spec.Recipients)
	slices.Sort(ids)
	for _, id := range ids {
		u, e := flowUser(tx, id, c.Version.Recipients[id])
		if e != nil {
			return e
		}
		if !maySendTo(c.Owner, u) || u.Revision != c.Version.Recipients[id] {
			return core.Denied
		}
		jobs, e := a.flowJobs(tx, u, &c.Version, true, false)
		if e != nil {
			return e
		}
		for _, d := range jobs {
			if idValue(d.ReleaseID) != idValue(original[d.FlowStep].ReleaseID) {
				return core.Conflict
			}
		}
		var out flowRun
		if e := createFlowRun(tx, u, c.Version, &x.ID, jobs, "inbox", fmt.Sprintf("inbox-%d-%d", x.ID, id), x.RequestID, &out); e != nil {
			return e
		}
	}
	return nil
}
func endFlow(tx *gorm.DB, x *flowRun, state, detail string, stopped *[]int64) error {
	now := time.Now()
	x.State = state
	x.EndedAt = &now
	x.NextCheck = nil
	x.Detail = detail
	if state != "succeeded" {
		for key, p := range x.Progress {
			if p.EndedAt == nil {
				p.State = "cancelled"
				p.EndedAt = &now
				x.Progress[key] = p
			}
		}
		var children []flowRun
		if x.OriginID == nil {
			if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("origin_id=? AND next_check IS NOT NULL", x.ID).Find(&children).Error; e != nil {
				return e
			}
		}
		for i := range children {
			if e := endFlow(tx, &children[i], "cancelled", "本批投递已终止", stopped); e != nil {
				return e
			}
		}
		var ids []int64
		if e := tx.Model(&AgentRun{}).Where("flow_run_id=? AND state IN ('queued','running')", x.ID).Pluck("id", &ids).Error; e != nil {
			return e
		}
		if len(ids) > 0 {
			if e := tx.Model(&AgentRun{}).Where("id IN ? AND state IN ('queued','running')", ids).Updates(obj{"state": "cancelled", "ended_at": now, "detail": "工作流已结束"}).Error; e != nil {
				return e
			}
			*stopped = append(*stopped, ids...)
		}
	}
	if e := tx.Save(x).Error; e != nil {
		return e
	}
	var u store.User
	if e := tx.Select("id,name").First(&u, x.OwnerID).Error; e != nil {
		return e
	}
	if e := emitCompletion(tx, x); e != nil {
		return e
	}
	return store.Audit(tx, u.Actor, "ai.flow.finish", fmt.Sprint(x.ID), state, x.RequestID)
}
