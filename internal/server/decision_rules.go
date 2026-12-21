package server

import (
	"context"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/core"
)

// Policies can request confirmation for a previously automatic choice. They
// cannot select another tool, award a failed check, or waive mandatory review.
type decisionPolicy struct {
	Scenario  string    `json:"scenario" gorm:"primaryKey"`
	Mode      string    `json:"mode"`
	Threshold int       `json:"threshold"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt"`
}

func (decisionPolicy) TableName() string { return "ai_decision_policies" }

type decisionEvent struct {
	ID         int64     `json:"id"`
	Scenario   string    `json:"scenario"`
	Mode       string    `json:"mode"`
	Threshold  int       `json:"threshold"`
	Revision   int64     `json:"revision"`
	Signal     string    `json:"signal"`
	Previous   string    `json:"previous"`
	Proposed   string    `json:"proposed"`
	Effective  string    `json:"effective"`
	Confidence int       `json:"confidence"`
	Reason     string    `json:"reason"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (decisionEvent) TableName() string { return "ai_decision_events" }
func (v *decisionEvent) compare() {
	v.Effective = v.Previous
	v.Proposed = v.Previous
	v.Confidence = 100
	switch {
	case v.Scenario == "routing" && v.Previous == "suggest" && v.Signal == "brief":
		v.Proposed = "choose"
		v.Confidence = 80
	case v.Scenario == "worker" && v.Previous == "accepted" && v.Signal == "retry":
		v.Proposed = "inspect"
		v.Confidence = 95
	case v.Scenario == "worker" && v.Previous == "accepted" && v.Signal == "tool":
		v.Proposed = "inspect"
		v.Confidence = 90
	case v.Scenario == "goal" && v.Previous == "accepted" && v.Signal == "revised":
		v.Proposed = "inspect"
		v.Confidence = 92
	case v.Scenario == "goal" && v.Previous == "accepted" && v.Signal == "shape":
		v.Proposed = "inspect"
		v.Confidence = 85
	}
	switch {
	case v.Proposed == v.Previous:
		v.Reason = "same"
	case v.Mode == "shadow":
		v.Reason = "shadow"
	case v.Confidence < v.Threshold:
		v.Reason = "low"
	case v.Mode == "active" && v.Threshold >= 50 && v.Threshold <= 100:
		v.Reason = "applied"
		v.Effective = v.Proposed
	default:
		v.Reason = "held"
	}
}
func decide(db *gorm.DB, scenario, prior, signal string) (string, error) {
	var p decisionPolicy
	if err := db.Where("scenario=?", scenario).First(&p).Error; err != nil {
		return prior, err
	}
	if p.Mode == "off" {
		return prior, nil
	}
	v := decisionEvent{Scenario: scenario, Mode: p.Mode, Revision: p.Revision, Threshold: p.Threshold, Signal: signal, Previous: prior, Effective: prior, Reason: "queued"}
	if p.Mode == "shadow" {
		// Enqueue only a categorical signal. If observation is saturated, leave
		// the previous behavior unchanged. Shadow records cannot dispatch work.
		err := db.Exec(`INSERT INTO ai_decision_events(scenario,mode,revision,threshold,signal,previous,effective)
   SELECT ?,?,?,?,?,?,? WHERE (SELECT count(*) FROM ai_decision_events WHERE reason='queued')<256`, v.Scenario, v.Mode, v.Revision, v.Threshold, v.Signal, v.Previous, v.Effective).Error
		return prior, err
	}
	v.compare()
	return v.Effective, db.Create(&v).Error
}
func (a *App) decisionLoop(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	sweep := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		db := a.DB.WithContext(ctx)
		_ = db.Transaction(func(tx *gorm.DB) error {
			var rows []decisionEvent
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("reason='queued' AND mode='shadow'").Order("id").Limit(64).Find(&rows).Error; err != nil {
				return err
			}
			for _, v := range rows {
				v.compare()
				if err := tx.Model(&v).Updates(obj{"proposed": v.Proposed, "confidence": v.Confidence, "reason": v.Reason}).Error; err != nil {
					return err
				}
			}
			return nil
		})
		if sweep%120 == 0 {
			db.Exec(`DELETE FROM ai_decision_events WHERE id IN(SELECT id FROM ai_decision_events WHERE created_at < now()-interval '30 days' ORDER BY created_at LIMIT 2000)`)
		}
		sweep++
	}
}
func (a *App) decisionHistory(r *request) (any, error) {
	rows := []decisionPolicy{}
	events := []decisionEvent{}
	if err := r.DB.Order("scenario").Find(&rows).Error; err != nil {
		return nil, err
	}
	if err := r.DB.Order("id DESC").Limit(120).Find(&events).Error; err != nil {
		return nil, err
	}
	return obj{"policies": rows, "events": events}, nil
}
func (a *App) changeDecision(r *request) (any, error) {
	var p decisionPolicy
	if err := r.BindJSON(&p); err != nil {
		return nil, err
	}
	if !slices.Contains([]string{"worker", "routing", "goal"}, p.Scenario) || !slices.Contains([]string{"off", "shadow", "active"}, p.Mode) || p.Threshold < 50 || p.Threshold > 100 {
		return nil, core.Bad("请核对场景、模式和置信度阈值")
	}
	err := r.manage(func(tx *gorm.DB) error {
		res := tx.Model(&decisionPolicy{}).Where("scenario=? AND revision=?", p.Scenario, p.Revision).Updates(obj{"mode": p.Mode, "threshold": p.Threshold, "revision": p.Revision + 1})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "ai.runtime.decision", fmt.Sprintf("%s · v%d · %s · %d", p.Scenario, p.Revision+1, p.Mode, p.Threshold))
	})
	return obj{"ok": true}, err
}
