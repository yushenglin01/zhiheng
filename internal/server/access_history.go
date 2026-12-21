package server

import (
	"encoding/json"

	"gorm.io/gorm"
	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// Only policy attributes are permitted in these records. Authentication
// material, SSO bindings and the raw user payload must never be serialized.
type policySnapshot struct {
	Name       string      `json:"name"`
	Active     bool        `json:"active"`
	Department string      `json:"department,omitempty"`
	Code       string      `json:"code,omitempty"`
	Grant      *core.Grant `json:"grant,omitempty"`
	*assignment
}

func roleState(role access.Role, grant core.Grant) *policySnapshot {
	return &policySnapshot{Name: role.Name, Active: role.Active, Code: role.Code, Grant: &grant}
}
func userState(u core.Actor, v *assignment) *policySnapshot {
	return &policySnapshot{Name: u.Name, Active: u.Active, Department: u.Dept, assignment: v}
}
func readState(tx *gorm.DB, u core.Actor) (*policySnapshot, error) {
	assignments, err := readAssignments(tx, []int64{u.ID})
	if err != nil {
		return nil, err
	}
	return userState(u, assignments[u.ID]), nil
}
func (r *request) auditAccess(tx *gorm.DB, action, target string, old, next *policySnapshot) error {
	e := store.Event{ActorID: r.Actor.ID, ActorName: r.Actor.Name, Action: action, Target: target, Outcome: "success", RequestID: r.RID}
	if err := tx.Create(&e).Error; err != nil {
		return err
	}
	return tx.Exec("INSERT INTO access_changes(event_id, previous, current_state) VALUES (?, ?::jsonb, ?::jsonb)", e.ID, core.JSON(old), core.JSON(next)).Error
}
func (a *App) changeDetail(r *request) (any, error) {
	var row struct{ Previous, CurrentState string }
	if e := r.DB.Table("access_changes").Where("event_id=?", r.ID()).Take(&row).Error; e != nil {
		return nil, e
	}
	return obj{"before": json.RawMessage(row.Previous), "after": json.RawMessage(row.CurrentState)}, nil
}

// Run the same policy binder used on the data path. This endpoint never
// executes the query and returns no data, SQL, samples or physical mappings.
func (a *App) checkEffective(r *request) (any, error) {
	var p struct {
		Source  int64    `json:"sourceId"`
		Action  string   `json:"action"`
		Metrics []string `json:"metrics"`
		Group   string   `json:"group"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !previewable(p.Action) || p.Source < 1 || len(p.Metrics) < 1 || len(p.Metrics) > 8 {
		return nil, core.Bad("请选择操作、数据源及 1 至 8 个指标")
	}
	var u store.User
	if e := r.DB.First(&u, r.ID()).Error; e != nil {
		return nil, e
	}
	deny := obj{"allowed": false, "reason": "没有单个角色同时覆盖本次操作、数据源和全部所选字段，或受个人权限限制。"}
	if e := access.Resolve(r.DB, &u.Actor); e != nil {
		if e == core.Denied {
			return deny, nil
		}
		return nil, e
	}
	u.Action = p.Action
	v, e := loadActive(r.DB, p.Source, u.Actor)
	if e == core.Denied {
		return deny, nil
	}
	if e != nil {
		return nil, e
	}
	plan := core.Plan{Source: p.Source, Metrics: p.Metrics, Group: p.Group, From: today(), To: today()}
	resolved, e := v.raw.Bind(u.Actor, plan, "")
	if e == core.Denied {
		return deny, nil
	}
	if e != nil {
		return nil, e
	}
	if e = freshQuery(r.DB, u.Actor, p.Source, v.release.ID); e != nil {
		return nil, e
	}
	if e = store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if e = r.Audit(r.DB, "policy.check", u.Login+" · "+p.Action); e != nil {
		return nil, e
	}
	f := resolved.Filter
	return obj{"allowed": true, "scope": resolved.ScopeName(), "all": f.All, "self": f.Self, "departments": f.Depts, "version": v.release.ID}, nil
}
