package server

import (
	"encoding/json"
	"fmt"
	"slices"

	"gorm.io/gorm"
	"zhiheng/internal/access"
	"zhiheng/internal/analytics"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type analyticsFollowup struct {
	TaskID                          int64 `gorm:"primaryKey;autoIncrement:false"`
	OwnerRevision, AssigneeRevision int64
	Definition, Policy              string
}

func (analyticsFollowup) TableName() string { return "analytics_followups" }

func resolveMember(db *gorm.DB, id, revision int64) (core.Actor, error) {
	var u store.User
	if id < 1 {
		return u.Actor, core.Denied
	}
	if e := db.Omit("password").First(&u, id).Error; e != nil {
		return u.Actor, e
	}
	if revision != 0 && u.Revision != revision {
		return u.Actor, core.Denied
	}
	err := access.Resolve(db, &u.Actor)
	return u.Actor, err
}

func containsRows(owner, recipient *core.RowFilter) bool {
	if owner == nil || recipient == nil {
		return false
	}
	if owner.All {
		return true
	}
	if recipient.All || recipient.Self {
		return false
	}
	return len(recipient.Depts) > 0 && !slices.ContainsFunc(recipient.Depts, func(d string) bool { return !slices.Contains(owner.Depts, d) })
}

func scopedPlan(db *gorm.DB, u core.Actor, p analytics.Plan) (*core.RowFilter, error) {
	ss, vs, err := dashboardSources(db, u, p.Sources)
	if err != nil {
		return nil, err
	}
	b, err := analytics.Bind(p, ss)
	if err != nil {
		return nil, err
	}
	scoped, err := scopeDashboard(b, vs, u)
	if err != nil {
		return nil, err
	}
	return scoped[0].Filter, nil
}
func monitorRecipient(db *gorm.DB, owner core.Actor, p analytics.Plan, id, revision int64) (*core.Actor, error) {
	u, e := resolveMember(db, id, revision)
	if e != nil {
		return nil, e
	}
	if u.ID == owner.ID || !owner.Admin() && (u.Admin() || u.Dept != owner.Dept) {
		return nil, core.Denied
	}
	if p.FilterBy != "" && owner.Dept != u.Dept {
		return nil, core.Bad("跨部门跟进请先移除筛选值")
	}
	u, e = analysisIdentity(u, len(p.Sources) > 1, "task:task:view", "task:task:submit")
	if e != nil {
		return nil, core.Denied
	}
	userRows, e := scopedPlan(db, u, p)
	if e != nil {
		return nil, core.Bad("负责人没有这份看板所需的查询权限")
	}
	ownerRows, e := scopedPlan(db, owner, p)
	if e != nil {
		return nil, e
	}
	if !containsRows(ownerRows, userRows) {
		return nil, core.Bad("负责人的可见范围需包含在你的授权范围内")
	}
	return &u, nil
}

// Tasks and events contain no amounts, group names or GPT output. The
// separate definition is only readable via a freshly authorized rerun.
func createFollowup(tx *gorm.DB, m monitor, p analytics.Plan, owner, recipient core.Actor) (int64, error) {
	body := "请打开经营分析，按你的可见范围复核变化，核对数据完整性和主要分组，提交原因、证据与下一步建议。预测仅作提示。"
	task := store.Task{OwnerID: owner.ID, AssigneeID: recipient.ID, Dept: recipient.Dept, Title: fmt.Sprintf("经营预警复核 · 巡检 #%d", m.ID), Body: body, Revision: 1, Stage: "open"}
	if e := tx.Create(&task).Error; e != nil {
		return 0, e
	}
	ev := store.TaskEvent{TaskID: task.ID, Revision: 1, ActorID: owner.ID, Body: body, Action: "create"}
	if e := tx.Create(&ev).Error; e != nil {
		return 0, e
	}
	f := analyticsFollowup{TaskID: task.ID, OwnerRevision: owner.Revision, AssigneeRevision: recipient.Revision, Definition: core.JSON(p), Policy: m.Policy}
	if e := tx.Create(&f).Error; e != nil {
		return 0, e
	}
	return task.ID, store.Audit(tx, owner, "task.create", fmt.Sprintf("#%d · monitor #%d", task.ID, m.ID), "success", fmt.Sprintf("monitor-%d-%d", m.ID, m.Attempt))
}

func (a *App) taskAnalysis(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var task store.Task
	if e := taskScope(r.DB, r.Actor).First(&task, r.ID()).Error; e != nil {
		return nil, e
	}
	if task.Stage == "canceled" || r.Actor.ID != task.OwnerID && r.Actor.ID != task.AssigneeID {
		return nil, core.Denied
	}
	var f analyticsFollowup
	if e := r.DB.Where("task_id=?", task.ID).First(&f).Error; e != nil {
		return nil, e
	}
	var p analytics.Plan
	var policy analytics.Policy
	if json.Unmarshal([]byte(f.Definition), &p) != nil || json.Unmarshal([]byte(f.Policy), &policy) != nil {
		return nil, core.Conflict
	}
	action, rev := "task:task:review", f.OwnerRevision
	if r.Actor.ID == task.AssigneeID {
		action, rev = "task:task:submit", f.AssigneeRevision
	}
	if rev != r.Actor.Revision {
		return nil, core.Denied
	}
	u, e := analysisIdentity(r.Actor, len(p.Sources) > 1, "task:task:view", action)
	if e != nil {
		return nil, e
	}
	catalog, e := readDashboardCatalog(r.DB, p.Sources)
	if e != nil {
		return nil, e
	}
	// Only an explicit second request may use newer snapshots. Keep the
	// assigned dates fixed and require identical definitions on every source.
	useLatest := r.Query("latest") == "1"
	ss, _, e := catalog.resolve(u, p.Sources, useLatest)
	if e != nil {
		return nil, e
	}
	changed := false
	for j, source := range ss {
		changed = changed || source.Ref != p.Sources[j]
		p.Sources[j] = source.Ref
	}
	report, e := a.inspectPlan(r.Ctx(), r.DB, analysisView{User: u, Plan: p, Sources: ss}, policy)
	if e != nil {
		return nil, e
	}
	var n int64
	if e = taskScope(r.DB, r.Actor).Model(&store.Task{}).Where("id=? AND revision=?", task.ID, task.Revision).Count(&n).Error; e != nil {
		return nil, e
	}
	if n != 1 {
		return nil, core.Conflict
	}
	audit := "task.analysis"
	if changed {
		audit = "task.analysis.latest"
		report.Rebased = true
	}
	if e = r.Audit(r.DB, audit, fmt.Sprint(task.ID)); e != nil {
		return nil, e
	}
	return report, freshDashboard(r.DB, u, ss)
}
