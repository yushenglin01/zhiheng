package server

import (
	"encoding/json"
	"fmt"
	"gorm.io/gorm"
	"strings"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/workflow"
)

func stampTask(d AgentRun, n workflow.Node) string {
	// Runtime parameter values vary, but the authorized question template
	// and all service bindings are part of the immutable publication.
	if strings.Contains(n.Question, "{{") {
		d.ExecutionInput = n.Question
	}
	return flowStamp(d)
}
func (v publication) validTask(d AgentRun) bool {
	for _, n := range v.Spec.Nodes {
		if n.Key == d.FlowStep && n.Kind == "agent" {
			q, e := n.Task(v.parameters)
			return e == nil && q == d.Question && stampTask(d, n) == v.Stamps[n.Key]
		}
	}
	return false
}
func computeFlow(spec workflow.Spec, x flowRun, params map[string]string, jobs map[string]AgentRun) (workflow.Context, error) {
	env := workflow.Context{Values: params, Spec: spec, Outputs: map[string]workflow.Value{}, FlowID: x.FlowID, At: x.CreatedAt}
	nodes := map[string]workflow.Node{}
	for _, n := range spec.Nodes {
		nodes[n.Key] = n
	}
	stack := map[string]bool{}
	var visit func(string) error
	visit = func(k string) error {
		if x.Progress[k].State != "succeeded" {
			return nil
		}
		if _, ok := env.Outputs[k]; ok {
			return nil
		}
		if stack[k] {
			return core.Conflict
		}
		stack[k] = true
		n := nodes[k]
		var v workflow.Value
		if n.Kind == "agent" {
			d := jobs[k]
			var ans aiAnswer
			if d.State != "succeeded" || json.Unmarshal([]byte(d.Output), &ans) != nil {
				return core.Conflict
			}
			v.Text = ans.Text
			if ans.Result != nil {
				v.Total = ans.Result.Total
			}
		} else {
			for _, parent := range n.Needs {
				if e := visit(parent); e != nil {
					return e
				}
			}
			text, e := env.Compose(n)
			if e != nil {
				return e
			}
			v.Text = text
		}
		env.Outputs[k] = v
		return nil
	}
	for _, n := range spec.Nodes {
		if e := visit(n.Key); e != nil {
			return env, e
		}
	}
	return env, nil
}

type journalEntry struct {
	ID        int64     `json:"id"`
	OwnerID   int64     `json:"-"`
	AgentID   int64     `json:"agentId"`
	FlowID    int64     `json:"flowId"`
	RunID     int64     `json:"runId"`
	Step      string    `json:"step"`
	Section   string    `json:"section"`
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

func (journalEntry) TableName() string { return "ai_flow_journal" }
func writeJournal(tx *gorm.DB, c flowContext, x flowRun) error {
	for _, n := range c.Version.Spec.Nodes {
		if n.Kind != "write_memory" || x.Progress[n.Key].State != "succeeded" {
			continue
		}
		if x.OriginID != nil || !agentAllowed(c.User, n.AgentID, "ai:agent:memory") {
			return core.Denied
		}
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338113,?)", int32(x.OwnerID)).Error; e != nil {
			return e
		}
		row := journalEntry{OwnerID: x.OwnerID, AgentID: n.AgentID, FlowID: x.FlowID, RunID: x.ID, Step: n.Key, Section: n.Section, Label: n.Name}
		scope := tx.Model(&journalEntry{}).Where("owner_id=? AND agent_id=? AND flow_id=? AND NOT retired", x.OwnerID, n.AgentID, x.FlowID)
		if n.Strategy != "append" {
			if n.Strategy != "overwrite" {
				scope = scope.Where("section=?", n.Section)
			}
			if n.Strategy == "upsert_kv" {
				scope = scope.Where("step=?", n.Key)
			}
			if e := scope.UpdateColumn("retired", true).Error; e != nil {
				return e
			}
		}
		if e := tx.Create(&row).Error; e != nil {
			return e
		}
	}
	return nil
}
func (a *App) flowJournal(r *request) (any, error) {
	if !r.Actor.Can("ai:flow:view") || !agentAllowed(r.Actor, r.ID(), "ai:agent:memory") {
		return nil, core.Denied
	}
	list := []journalEntry{}
	if e := r.DB.Table("ai_flow_journal j").Select("j.*").Joins("JOIN ai_flow_runs f ON f.id=j.run_id AND f.state='succeeded' AND f.user_revision=?", r.Actor.Revision).Where("j.owner_id=? AND j.agent_id=? AND NOT j.retired", r.Actor.ID, r.ID()).Order("j.id DESC").Limit(100).Scan(&list).Error; e != nil {
		return nil, e
	}
	return list, nil
}
func (a *App) retireJournal(r *request) (any, error) {
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		res := tx.Model(&journalEntry{}).Where("owner_id=? AND id=? AND NOT retired", r.Actor.ID, r.ID()).UpdateColumn("retired", true)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Missing
		}
		return r.Audit(tx, "ai.flow.journal.retire", fmt.Sprint(r.ID()))
	})
}
