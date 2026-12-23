package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func (a *App) boardLoop(ctx context.Context) {
	tick := time.NewTicker(550 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if !a.ready.Load() {
			continue
		}
		for n := 0; n < 8 && ctx.Err() == nil; n++ {
			more, e := a.boardTick(ctx)
			if e != nil && ctx.Err() == nil {
				slog.Warn("task board reconciliation failed", "type", fmt.Sprintf("%T", e))
			}
			if !more || e != nil {
				break
			}
		}
	}
}
func (a *App) boardTick(ctx context.Context) (bool, error) {
	var b board
	var stopped []int64
	err := a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("next_at<=now()").Order("next_at,id").First(&b).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		if time.Now().After(b.ExpiresAt) {
			return endBoard(tx, &b, "expired", "已到截止时间", &stopped)
		}
		u, e := flowUser(tx, b.OwnerID, b.OwnerRevision)
		if e == nil && !b.allows(u) {
			e = core.Denied
		}
		if e == nil && b.Kind == "team" {
			_, e = activeTeam(tx, u, idValue(b.TeamID), b.TeamRevision)
		}
		if e != nil {
			if !businessFailure(e) {
				return e
			}
			return endBoard(tx, &b, "denied", "团队或发起人权限已变化", &stopped)
		}
		return a.advanceBoard(tx, u, &b)
	})
	if err == nil {
		for _, id := range stopped {
			a.abortRun(id)
		}
	}
	return b.ID != 0, err
}

func endBoard(tx *gorm.DB, b *board, state, issue string, stopped *[]int64) error {
	for i, s := range b.Steps {
		if s.State == "accepted" {
			continue
		}
		if s.JobID > 0 {
			*stopped = append(*stopped, s.JobID)
		}
		s.State = "cancelled"
		b.Steps[i] = s
	}
	if e := tx.Model(&AgentRun{}).Where("board_id=? AND state IN ('pending','queued','running')", b.ID).Updates(obj{"state": "cancelled", "detail": issue, "ended_at": time.Now()}).Error; e != nil {
		return e
	}
	if b.Policy != nil {
		if e := tx.Model(&goalAttempt{}).Where("board_id=? AND state IN ('assigned','inspect')", b.ID).Updates(obj{"state": state, "detail": issue, "ended_at": time.Now()}).Error; e != nil {
			return e
		}
	}
	b.State = state
	b.Issue = issue
	b.NextAt = nil
	b.Revision++
	b.record(0, "系统", state, issue)
	if e := tx.Save(b).Error; e != nil {
		return e
	}
	return store.Audit(tx, core.Actor{ID: b.OwnerID, Name: "任务调度"}, "ai."+b.Kind+"."+state, fmt.Sprint(b.ID), state, b.RequestID)
}

func lockQueue(tx *gorm.DB, id int64) (int, error) {
	if e := tx.Exec("SELECT pg_advisory_xact_lock(716338110,?)", int32(id)).Error; e != nil {
		return 0, e
	}
	var count int64
	e := tx.Model(&AgentRun{}).Where("user_id=? AND state IN ('pending','queued','running')", id).Count(&count).Error
	return max(0, 20-int(count)), e
}
func (b board) ready(v workOrder) bool {
	for _, n := range v.Needs {
		if n < 1 || n > len(b.Steps) || b.Steps[n-1].State != "accepted" {
			return false
		}
	}
	return true
}
func (a *App) advanceBoard(tx *gorm.DB, u core.Actor, b *board) error {
	// No network access or model call while holding the board row lock.
	var jobs []AgentRun
	if e := tx.Select("id,state,detail,reason").Where("board_id=?", b.ID).Find(&jobs).Error; e != nil {
		return e
	}
	byID := map[int64]AgentRun{}
	for _, j := range jobs {
		byID[j.ID] = j
	}
	dirty := false
	for i := range b.Steps {
		s := &b.Steps[i]
		if s.JobID == 0 || s.State == "accepted" || s.State == "inspect" || s.State == "blocked" {
			continue
		}
		j, ok := byID[s.JobID]
		if !ok {
			return core.Conflict
		}
		if s.State == j.State {
			continue
		}
		dirty = true
		switch j.State {
		case "succeeded":
			s.State = "accepted"
			if b.Inspect && s.PlanRole != "decision" {
				s.State = "inspect"
			}
			if b.Policy != nil {
				if e := b.evaluateGoal(tx, i, j); e != nil {
					return e
				}
			} else {
				if s.PlanRole != "decision" {
					signal := "plain"
					if len(s.Past) > 0 {
						signal = "retry"
					} else if s.Kind == "tool" {
						signal = "tool"
					}
					decision, err := decide(tx, "worker", s.State, signal)
					if err != nil {
						return err
					}
					s.State = decision
				}
				b.record(i+1, s.Agent, s.State, map[bool]string{true: "已提交，需要验收", false: "已完成"}[s.State == "inspect"])
			}
		case "pending", "queued", "running":
			s.State = j.State
		default:
			s.State = "blocked"
			s.Issue = j.Detail
			if j.State == "rejected" {
				s.Issue = "审批驳回 " + j.Reason
			}
			if s.Issue == "" {
				s.Issue = "步骤未完成，请核实后重试"
			}
			if b.Policy != nil {
				if e := b.evaluateGoal(tx, i, j); e != nil {
					return e
				}
			} else {
				b.record(i+1, s.Agent, "blocked", s.Issue)
			}
		}
	}
	if b.Planning != nil && b.State != "paused" {
		advance := a.advancePlan
		if b.Planning.Crew != nil {
			advance = a.advanceCrew
		}
		changed, e := advance(tx, u, b)
		if e != nil {
			return e
		}
		dirty = dirty || changed
	}
	slots := -1
	var needInput bool
	var delayed *time.Time
	if b.State != "paused" {
		for i := range b.Steps {
			s := &b.Steps[i]
			if s.State != "waiting" || !b.ready(s.Task) {
				continue
			}
			if b.Policy != nil {
				if strings.Contains(s.Task.Question, "{{input}}") && s.Supplied == "" {
					needInput = true
					break
				}
				if b.goalBudgetStop(s) {
					dirty = true
					break
				}
				if b.Policy.After != nil && b.Policy.After.After(time.Now()) {
					delayed = b.Policy.After
					break
				}
				b.Policy.After = nil
			}
			if slots < 0 {
				n, e := lockQueue(tx, u.ID)
				if e != nil {
					return e
				}
				slots = min(n, 8)
			}
			if slots == 0 {
				break
			}
			d, e := a.stageAssignment(tx, u, b, s)
			dirty = true
			if e != nil {
				if !businessFailure(e) {
					return e
				}
				s.State = "blocked"
				s.Issue = "配置、版本或权限变化，请检查后改派"
				b.record(i+1, s.Agent, s.State, s.Issue)
				continue
			}
			d.BoardID = &b.ID
			if b.Kind == "team" && b.Share && d.Kind == "chat" {
				who, e := delegatedIdentity(u, d.AgentID, d.Delegation)
				if e != nil {
					return e
				}
				if e := attachGrowth(tx, who, &d); e != nil {
					return e
				}
			}
			d.PublicKey = fmt.Sprintf("board-%d-%d-%d", b.ID, i+1, len(s.Past))
			if s.Task.Consult {
				for _, dep := range s.Task.Needs {
					id := b.Steps[dep-1].JobID
					if id == 0 {
						return core.Conflict
					}
					d.ContextIDs = append(d.ContextIDs, id)
				}
			}
			if e := tx.Create(&d).Error; e != nil {
				return e
			}
			if e := b.beginGoalAttempt(tx, i, d); e != nil {
				return e
			}
			s.JobID = d.ID
			s.State = d.State
			slots--
			b.record(i+1, s.Agent, "assigned", s.Task.Title)
			if e := store.Audit(tx, u, "ai."+b.Kind+".dispatch", fmt.Sprintf("#%d · %d · #%d", b.ID, i+1, d.ID), d.State, b.RequestID); e != nil {
				return e
			}
		}
	}
	var busy, blocked, inspect, waiting bool
	done := 0
	for _, s := range b.Steps {
		switch s.State {
		case "waiting":
			waiting = waiting || b.ready(s.Task)
		case "blocked":
			blocked = true
		case "inspect":
			inspect = true
		case "accepted":
			done++
		default:
			busy = true
		}
	}
	state := "working"
	wait := time.Second
	switch {
	case done == len(b.Steps) && (b.Planning == nil || b.Planning.Phase == "finished"):
		state = "completed"
	case b.State == "paused":
		state = "paused"
		if !busy {
			wait = 30 * time.Second
		}
	case needInput:
		state = "needs_input"
		wait = 30 * time.Second
	case delayed != nil:
		state = "cooldown"
		wait = time.Until(*delayed)
	case busy || waiting:
	case blocked:
		state = "blocked"
		wait = 30 * time.Second
	case inspect:
		state = "inspect"
		wait = 30 * time.Second
	case b.Planning != nil && b.Planning.Crew != nil && b.Planning.Phase == "staff" && done == len(b.Steps):
		// Staffing is waiting for the administrative lock.
	default:
		return core.Conflict
	}
	if b.State != state {
		dirty = true
		b.State = state
	}
	now := time.Now()
	next := now.Add(wait)
	if next.After(b.ExpiresAt) {
		next = b.ExpiresAt
	}
	b.NextAt = &next
	if state == "completed" {
		if e := b.verifyChecklist(tx); e != nil {
			return e
		}
		b.NextAt = nil
		if e := queueNotice(tx, b.OwnerID, "board.finished", b.ID, state, ""); e != nil {
			return e
		}
		b.record(0, b.Title, "completed", fmt.Sprintf("本轮完成 %d 项任务，结果按当前权限汇总", done))
		if e := store.Audit(tx, u, "ai."+b.Kind+".finish", fmt.Sprint(b.ID), "success", b.RequestID); e != nil {
			return e
		}
	}
	if !dirty {
		return tx.Model(b).UpdateColumn("next_at", next).Error
	}
	b.Revision++
	return tx.Save(b).Error
}
