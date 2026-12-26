package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func taskScope(db *gorm.DB, a core.Actor) *gorm.DB {
	if a.Admin() {
		return db
	}
	return db.Where("dept=? AND (owner_id=? OR assignee_id=?)", a.Dept, a.ID, a.ID)
}
func (a *App) tasks(r *request) (any, error) {
	list := []store.Task{}
	q := taskScope(r.DB, r.Actor)
	if stage := r.Query("stage"); stage != "" {
		q = q.Where("stage=?", stage)
	}
	if e := q.Order("updated_at DESC").Limit(150).Find(&list).Error; e != nil {
		return nil, e
	}
	return list, nil
}
func (a *App) task(r *request) (any, error) {
	var t store.Task
	if e := taskScope(r.DB, r.Actor).First(&t, r.ID()).Error; e != nil {
		return nil, e
	}
	history := []store.TaskEvent{}
	if e := r.DB.Where("task_id=?", t.ID).Order("revision").Find(&history).Error; e != nil {
		return nil, e
	}
	var linked int64
	if r.Token == nil && t.Stage != "canceled" && (t.OwnerID == r.Actor.ID || t.AssigneeID == r.Actor.ID) {
		if e := r.DB.Model(&analyticsFollowup{}).Where("task_id=?", t.ID).Count(&linked).Error; e != nil {
			return nil, e
		}
	}
	return obj{"task": t, "events": history, "followup": linked == 1}, nil
}

// Re-execute the task's original plan with the viewer's identity. Refuse
// stale inputs instead of silently reviewing a different data snapshot.
func (a *App) taskQuery(r *request) (any, error) {
	var t store.Task
	if e := taskScope(r.DB, r.Actor).First(&t, r.ID()).Error; e != nil {
		return nil, e
	}
	if t.ReleaseID == nil || t.Stage == "canceled" {
		return nil, core.Missing
	}
	if !a.limiter.Take("query:"+r.Actor.Login, 100, time.Minute) {
		return nil, core.Fail(429, "查询过于频繁")
	}
	var p core.Plan
	if e := json.Unmarshal([]byte(t.Plan), &p); e != nil {
		return nil, e
	}
	result, e := a.execute(r.Ctx(), r.Actor, p, *t.ReleaseID)
	if e != nil {
		return nil, e
	}
	var count int64
	if e := taskScope(r.DB, r.Actor).Model(&store.Task{}).Where("id=? AND revision=?", t.ID, t.Revision).Count(&count).Error; e != nil {
		return nil, e
	}
	if count != 1 {
		return nil, core.Conflict
	}
	if e = r.Audit(r.DB, "task.query", fmt.Sprint(t.ID)); e != nil {
		return nil, e
	}
	return result, freshQuery(r.DB, r.Actor, p.Source, *t.ReleaseID)
}
func taskAudit(tx *gorm.DB, r *request, t store.Task, action, text string) error {
	event := store.TaskEvent{TaskID: t.ID, Revision: t.Revision, ActorID: r.Actor.ID, Action: action, Body: text}
	if e := tx.Create(&event).Error; e != nil {
		return e
	}
	return r.Audit(tx, "task."+action, fmt.Sprintf("#%d v%d", t.ID, t.Revision))
}
func validBody(s string) bool {
	return strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 6000 && !strings.ContainsRune(s, 0)
}
func (a *App) createTask(r *request) (any, error) {
	var p struct {
		Title      string     `json:"title"`
		Body       string     `json:"body"`
		AssigneeID int64      `json:"assigneeId"`
		Query      *core.Plan `json:"query"`
		Version    int64      `json:"version"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 90) || !validBody(p.Body) || p.AssigneeID == r.Actor.ID || p.AssigneeID < 1 {
		return nil, core.Bad("请填写任务标题、要求，并选择另一位成员")
	}
	var t store.Task
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		var u store.User
		if e := tx.First(&u, p.AssigneeID).Error; e != nil {
			return e
		}
		if access.Resolve(tx, &u.Actor) != nil || !u.Can("task:task:view") || !u.Active || u.MustChange || (!r.Actor.Admin() && (u.Dept != r.Actor.Dept || u.Admin())) {
			return core.Denied
		}
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		t = store.Task{Title: p.Title, OwnerID: r.Actor.ID, AssigneeID: u.ID, Dept: u.Dept, Body: p.Body, Stage: "open", Revision: 1}
		if p.Query != nil {
			v, e := loadActive(tx, p.Query.Source, r.Actor)
			if e != nil {
				return e
			}
			if p.Version != v.release.ID {
				return core.Conflict
			}
			_, err1 := v.raw.Bind(r.Actor, *p.Query, "")
			_, err2 := v.raw.Bind(u.Actor.WithAction("task:task:view"), *p.Query, "")
			if err1 != nil || err2 != nil {
				return core.Bad("任务负责人没有查询所需的全部权限")
			}
			if p.Query.FilterBy != "" && u.Dept != r.Actor.Dept {
				return core.Bad("跨部门复核请移除查询筛选值")
			}
			t.ReleaseID = &v.release.ID
			t.Plan = core.JSON(*p.Query)
		}
		if e := tx.Create(&t).Error; e != nil {
			return e
		}
		return taskAudit(tx, r, t, "create", p.Body)
	})
	return t, e
}
func (a *App) transition(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Action   string `json:"action"`
		Publish  bool   `json:"publish"`
		Body     string `json:"body"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	code := map[string]string{"submit": "submit", "approve": "review", "return": "review", "cancel": "cancel"}[p.Action]
	if code != "" && !r.Actor.Can("task:task:"+code) {
		return nil, core.Denied
	}
	if p.Publish && (p.Action != "approve" || !r.Actor.Can("task:task:archive")) {
		return nil, core.Denied
	}
	if (!validBody(p.Body) && p.Body != "") || ((p.Action == "submit" || p.Action == "return") && p.Body == "") {
		return nil, core.Bad("请填写交付内容或退回理由，限 6000 字")
	}
	var t store.Task
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := taskScope(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&t, r.ID()).Error; e != nil {
			return e
		}
		if t.Revision != p.Revision {
			return core.Conflict
		}
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		switch p.Action {
		case "submit":
			if t.AssigneeID != r.Actor.ID || (t.Stage != "open" && t.Stage != "returned") {
				return core.Denied
			}
			t.Result = p.Body
			t.Stage = "review"
		case "approve", "return":
			if t.OwnerID != r.Actor.ID || t.AssigneeID == r.Actor.ID || t.Stage != "review" {
				return core.Denied
			}
			t.Comment = p.Body
			t.Stage = "approved"
			if p.Action == "return" {
				t.Stage = "returned"
			} else if p.Publish {
				if t.DocumentID != nil || (!r.Actor.Admin() && r.Actor.Dept != t.Dept) {
					return core.Denied
				}
				// Only the explicitly approved, human-submitted text is copied.
				// The locked task row, document and audit write commit atomically.
				doc := store.Document{Title: "任务复核 · " + t.Title, Body: t.Result, Dept: t.Dept, Level: "manager", OwnerID: r.Actor.ID, Revision: 1}
				if e := tx.Create(&doc).Error; e != nil {
					return e
				}
				t.DocumentID = &doc.ID
				if e := r.Audit(tx, "task.publish", fmt.Sprintf("#%d → #%d", t.ID, doc.ID)); e != nil {
					return e
				}
			}
		case "cancel":
			if t.OwnerID != r.Actor.ID || t.Stage == "approved" || t.Stage == "canceled" {
				return core.Denied
			}
			t.Stage = "canceled"
		default:
			return core.Bad("任务操作不正确")
		}
		t.Revision++
		if e := tx.Save(&t).Error; e != nil {
			return e
		}
		return taskAudit(tx, r, t, p.Action, p.Body)
	})
	return t, e
}
