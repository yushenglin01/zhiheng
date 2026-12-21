package server

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"slices"
	"time"
	"zhiheng/internal/core"
)

const recoveryCode = "ai:runtime:recover"

// The regular worker timeout is 80s. An already requested cancellation has
// a separate grace period. Never treat queued work or pending review as hung.
const overdueRun = "state='running' AND (started_at<now()-interval '90 seconds' OR stop_requested_at<now()-interval '15 seconds')"

type recovery struct {
	ID        int64     `json:"id"`
	ActorID   int64     `json:"actorId"`
	RunID     int64     `json:"runId"`
	AgentID   int64     `json:"agentId"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"createdAt"`
}

func (recovery) TableName() string { return "ai_recoveries" }
func (a *App) recoverableRuns(r *request) (any, error) {
	var rows []struct {
		ID              int64      `json:"id"`
		AgentName       string     `json:"agentName"`
		Phase           string     `json:"phase"`
		StartedAt       *time.Time `json:"startedAt"`
		StopRequestedAt *time.Time `json:"stopRequestedAt"`
	}
	events := []recovery{}
	if err := filterEmployees(r.DB.Table("ai_runs"), r.Actor, recoveryCode, "agent_id").Select("id,agent_name,phase,started_at,stop_requested_at").Where(overdueRun).Limit(100).Order("started_at").Scan(&rows).Error; err != nil {
		return nil, err
	}
	if err := filterEmployees(r.DB, r.Actor, recoveryCode, "agent_id").Order("id DESC").Limit(50).Find(&events).Error; err != nil {
		return nil, err
	}
	return obj{"candidates": rows, "events": events}, nil
}
func (a *App) forceRecover(r *request) (any, error) {
	var p struct {
		IDs    []int64 `json:"ids"`
		Reason string  `json:"reason"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if len(p.IDs) == 0 || len(p.IDs) > 50 || !core.Text(p.Reason, 160) {
		return nil, core.Bad("请选择 1 至 50 个异常运行，并说明原因")
	}
	slices.Sort(p.IDs)
	if p.IDs[0] <= 0 || len(slices.Compact(p.IDs)) != len(p.IDs) {
		return nil, core.Bad("运行编号无效或重复")
	}
	done := []int64{}
	err := r.manage(func(tx *gorm.DB) error {
		var rows []AgentRun
		q := filterEmployees(tx, r.Actor, recoveryCode, "agent_id")
		if e := q.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Select("id,agent_id").Where("id IN ?", p.IDs).Where(overdueRun).Order("id").Find(&rows).Error; e != nil {
			return e
		}
		for _, d := range rows {
			if !agentAllowed(r.Actor, d.AgentID, recoveryCode) || !agentAllowed(r.Actor, d.AgentID, "ai:runtime:cancel") {
				return core.Denied
			}
			result := tx.Model(&AgentRun{}).Where("id=?", d.ID).Where(overdueRun).Updates(obj{"state": "failed", "detail": "管理员已回收失去响应的运行，请核实原操作后再决定是否重试", "phase": "强制回收", "ended_at": time.Now()})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				continue
			}
			if err := tx.Model(&usageRow{}).Where("run_id=? AND state='running'", d.ID).Update("state", "interrupted").Error; err != nil {
				return err
			}
			if err := tx.Create(&recovery{ActorID: r.Actor.ID, RunID: d.ID, AgentID: d.AgentID, Reason: p.Reason}).Error; err != nil {
				return err
			}
			done = append(done, d.ID)
		}
		return r.Audit(tx, "ai.run.recover", fmt.Sprintf("已回收 %d · 跳过 %d", len(done), len(p.IDs)-len(done)))
	})
	if err == nil {
		for _, id := range done {
			a.abortRun(id)
		}
	}
	return obj{"recovered": done, "skipped": len(p.IDs) - len(done)}, err
}
