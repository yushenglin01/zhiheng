package server

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
	"zhiheng/internal/telemetry"
)

type tracePolicy struct {
	ID            int        `json:"-"`
	Target        string     `json:"-"`
	Enabled       bool       `json:"enabled"`
	SamplePercent int        `json:"samplePercent"`
	CheckedAt     *time.Time `json:"checkedAt"`
	Since         *time.Time `json:"since"`
	Revision      int64      `json:"revision"`
}

func (tracePolicy) TableName() string { return "telemetry_policy" }
func (a *App) traceDestination() string {
	v := a.Cfg.Services.Langfuse
	if v.Endpoint == "" {
		return ""
	}
	return tokenHash(core.JSON([]string{v.Endpoint, v.ProjectID, v.SecretKey}))
}
func (a *App) traceConfig(r *request) (any, error) {
	var v tracePolicy
	if err := r.DB.First(&v, 1).Error; err != nil {
		return nil, err
	}
	digest := a.traceDestination()
	if v.Target != digest {
		v.Enabled = false
		v.CheckedAt = nil
		v.Since = nil
	}
	var totals struct {
		Sent   int64      `json:"sent"`
		Retry  int64      `json:"retry"`
		Failed int64      `json:"failed"`
		Last   *time.Time `json:"last"`
	}
	if err := r.DB.Raw(`SELECT count(*) FILTER (WHERE delivered) AS sent,
 count(*) FILTER (WHERE NOT delivered AND attempts<3) AS retry,
 count(*) FILTER (WHERE NOT delivered AND attempts>=3) AS failed,
 max(updated_at) AS last FROM telemetry_receipts WHERE updated_at>=now()-interval '24 hours'`).Scan(&totals).Error; err != nil {
		return nil, err
	}
	return obj{"available": digest != "", "policy": v, "stats": totals}, store.Fresh(r.DB, r.Actor)
}
func (a *App) probeTracing(r *request) (any, error) {
	var p struct {
		Confirm  bool  `json:"confirm"`
		Revision int64 `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	target := a.traceDestination()
	if target == "" || !p.Confirm {
		return nil, core.Bad("请先登记内网追踪目标并确认发送合成事件")
	}
	if !a.limiter.Take("trace:"+r.Actor.Login, 5, time.Minute) {
		return nil, core.Fail(429, "请稍后再测")
	}
	now := time.Now().UTC()
	rows := []telemetry.Observation{{Kind: "probe", State: "succeeded", Start: now.Add(-time.Millisecond), End: now}}
	err := telemetry.Export(r.Ctx(), a.Cfg.Services.Langfuse, a.Cfg.Key, a.spaceID, rows)
	if err != nil {
		_ = store.Audit(r.DB, r.Actor, "telemetry.probe", "合成事件", "failed", r.RID)
		return nil, core.Fail(502, "测试未通过，请核对内网地址、证书、项目凭据与 OTLP 协议")
	}
	e := r.manage(func(tx *gorm.DB) error {
		var v tracePolicy
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, 1).Error; err != nil {
			return err
		}
		if v.Revision != p.Revision {
			return core.Conflict
		}
		if v.Target != target {
			v.Enabled = false
			v.Since = nil
		}
		v.Target = target
		v.CheckedAt = &now
		v.Revision++
		if err := tx.Save(&v).Error; err != nil {
			return err
		}
		return r.Audit(tx, "telemetry.probe", "合成事件")
	})
	return obj{"ok": true}, e
}
func (a *App) saveTracing(r *request) (any, error) {
	var p struct {
		Revision      int64 `json:"revision"`
		Enabled       *bool `json:"enabled"`
		SamplePercent int   `json:"samplePercent"`
		Confirm       bool  `json:"confirm"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if p.Enabled == nil || p.SamplePercent < 1 || p.SamplePercent > 100 || *p.Enabled && !p.Confirm {
		return nil, core.Bad("请确认脱敏字段并选择 1–100 的采样百分比")
	}
	var v tracePolicy
	e := r.manage(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&v, 1).Error; err != nil {
			return err
		}
		if v.Revision != p.Revision {
			return core.Conflict
		}
		if *p.Enabled {
			if v.CheckedAt == nil || time.Since(*v.CheckedAt) > 15*time.Minute || v.Target == "" || v.Target != a.traceDestination() {
				return core.Bad("请先在 15 分钟内完成当前端点的连接测试")
			}
			if !v.Enabled || v.SamplePercent != p.SamplePercent {
				now := time.Now().UTC()
				v.Since = &now
			}
		} else {
			v.Since = nil
			v.CheckedAt = nil
		}
		v.Enabled = *p.Enabled
		v.SamplePercent = p.SamplePercent
		v.Revision++
		if e := tx.Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "telemetry.policy", fmt.Sprintf("启用 %t · 采样 %d%%", v.Enabled, v.SamplePercent))
	})
	return v, e
}
func (a *App) telemetryLoop(ctx context.Context) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	lastCleanup := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Since(lastCleanup) > time.Hour {
			if err := a.DB.WithContext(ctx).Exec("DELETE FROM telemetry_receipts WHERE updated_at<now()-interval '36 hours'").Error; err == nil {
				lastCleanup = time.Now()
			}
		}
		if err := a.exportTraces(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("local trace batch deferred")
		}
	}
}

// Use a separate worker and a shared lock on the single tracing setting.
// Disabling waits for the current bounded send and prevents new sends.
// No business row is locked while waiting on the collector.
func (a *App) exportTraces(ctx context.Context) error {
	db := a.DB.WithContext(ctx)
	return db.Transaction(func(tx *gorm.DB) error {
		var v tracePolicy
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&v, 1).Error; err != nil {
			return err
		}
		if !v.Enabled || v.Target == "" || v.Target != a.traceDestination() || v.Since == nil {
			return nil
		}
		var rows []telemetry.Observation
		if err := tx.Raw(`SELECT r.id,r.kind,r.state,r.started_at AS "start",r.ended_at AS "end"
   FROM ai_runs r LEFT JOIN telemetry_receipts t ON t.run_id=r.id
   WHERE r.started_at>=? AND r.ended_at>=now()-interval '24 hours' AND r.ended_at>=r.started_at
    AND r.state IN ('succeeded','failed','cancelled','denied','expired','rejected')
    AND r.kind IN ('chat','knowledge','tool','data')
    AND (t.run_id IS NULL OR (NOT t.delivered AND t.attempts<3 AND t.next_at<=now()))
    AND mod(hashtextextended(r.id::text,0) & 2147483647,100) < ?
   ORDER BY r.ended_at,r.id LIMIT 32`, *v.Since, v.SamplePercent).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		sent := telemetry.Export(ctx, a.Cfg.Services.Langfuse, a.Cfg.Key, a.spaceID, rows) == nil
		for _, v := range rows {
			if e := tx.Exec(`INSERT INTO telemetry_receipts(run_id,delivered,attempts,next_at)
    VALUES(?,?,1,now()+interval '15 seconds') ON CONFLICT(run_id) DO UPDATE
    SET delivered=excluded.delivered, attempts=telemetry_receipts.attempts+1,
     updated_at=now(), next_at=now()+interval '2 minutes'`, v.ID, sent).Error; e != nil {
				return e
			}
		}
		return nil
	})
}
