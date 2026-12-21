package server

import (
	"fmt"
	"gorm.io/gorm"
	"time"
	"zhiheng/internal/core"
	"zhiheng/internal/rules"
	"zhiheng/internal/store"
)

// Immediate runs enter the usual durable dispatch and rate-limit path. They
// have their own idempotency key and never advance the cron cursor.
func (a *App) triggerNow(r *request) (any, error) {
	var in struct {
		Revision int64  `json:"revision"`
		Key      string `json:"key"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	if !jobID.MatchString(in.Key) {
		return nil, core.Bad("缺少有效请求编号")
	}
	if !a.limiter.Take("cron-now:"+r.Actor.Login, 16, time.Minute) {
		return nil, core.Fail(429, "手动触发过于频繁")
	}
	var id int64
	e := r.manage(func(tx *gorm.DB) error {
		t, e := lockRule(tx, r, in.Revision)
		if e != nil {
			return e
		}
		if t.Pattern != "cron" || !t.Enabled || t.OwnerRevision != r.Actor.Revision {
			return core.Conflict
		}
		stamp := t.Stamp
		if e = a.checkTrigger(tx, r.Actor, &t); e != nil {
			return e
		}
		if stamp != t.Stamp {
			return core.Conflict
		}
		event := rules.Event{Message: rules.Message{Topic: "cron", EventID: fmt.Sprintf("%d-%s", t.Revision, in.Key)}}
		if id, e = enqueueSignal(tx, t, "manual", event, nil); e != nil {
			return e
		}
		return r.Audit(tx, "trigger.now", fmt.Sprintf("#%d · 事件 #%d", t.ID, id))
	})
	return obj{"id": id}, e
}

type scheduleRow struct {
	ID       int64      `json:"id"`
	Kind     string     `json:"kind"`
	Name     string     `json:"name"`
	Details  string     `json:"details"`
	Revision int64      `json:"revision"`
	Next     *time.Time `json:"nextAt,omitempty"`
	CanRun   bool       `json:"canRun"`
}
type liveWork struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
}

func (a *App) scheduledWork(r *request) (any, error) {
	plans := []scheduleRow{}
	active := []liveWork{}
	u := r.Actor
	db := r.DB
	var rules []autoTrigger
	if e := ownRules(db, u).Where("pattern='cron'").Order("id DESC").Find(&rules).Error; e != nil {
		return nil, e
	}
	for _, t := range rules {
		plans = append(plans, scheduleRow{t.ID, "cron", t.Name, t.Spec.Filter.Expression + " · " + t.Spec.Filter.Zone, t.Revision, t.NextAt, t.Enabled && t.OwnerRevision == u.Revision && u.Can("ai:trigger:run")})
	}
	if e := db.Raw("SELECT x.id,'trigger' AS kind,t.name,x.state,x.created_at FROM ai_events x JOIN ai_triggers t ON x.trigger_id=t.id WHERE t.owner_id=? AND x.state='queued' ORDER BY x.id LIMIT 200", u.ID).Scan(&active).Error; e != nil {
		return nil, e
	}
	if u.Can("ai:run:view") {
		var rows []AgentRun
		if e := db.Select("id,agent_id,agent_name,state,created_at").Where("user_id=? AND user_revision=? AND NOT hidden AND state IN ('running','queued','pending')", u.ID, u.Revision).Order("id").Limit(200).Find(&rows).Error; e != nil {
			return nil, e
		}
		for _, x := range rows {
			if agentAllowed(u, x.AgentID, "ai:run:view") {
				active = append(active, liveWork{x.ID, "agent", x.AgentName, x.State, x.CreatedAt})
			}
		}
	}
	if u.Can("ai:flow:view") {
		var items []flow
		if e := db.Where("owner_id=? AND enabled AND next_at IS NOT NULL", u.ID).Order("next_at").Find(&items).Error; e != nil {
			return nil, e
		}
		for _, x := range items {
			v, e := published(db, x.ID, x.Version)
			if e != nil {
				return nil, e
			}
			plans = append(plans, scheduleRow{x.ID, "flow", v.Spec.Name, fmt.Sprintf("已发布 v%d", x.Version), x.Version, x.NextAt, u.Can("ai:flow:run") && v.UserRevision == u.Revision})
		}
		var rows []flowRun
		if e := db.Select("id,title,state,created_at").Where("owner_id=? AND user_revision=? AND ended_at IS NULL", u.ID, u.Revision).Order("id").Limit(200).Find(&rows).Error; e != nil {
			return nil, e
		}
		for _, x := range rows {
			active = append(active, liveWork{x.ID, "flow", x.Title, x.State, x.CreatedAt})
		}
	}
	if u.Can(labPermission) {
		var books []wikiBook
		if e := db.Where("owner_id=?", u.ID).Find(&books).Error; e != nil {
			return nil, e
		}
		for _, b := range books {
			if _, e := b.labAccess(db, u, false); e != nil {
				continue
			}
			p, e := b.labSettings(db)
			if e != nil {
				return nil, e
			}
			if p.Recipe.Auto || p.Recipe.Daily {
				label := "每日离线处理"
				if p.Recipe.Auto {
					label = "资料更新时加工"
					if p.Recipe.Daily {
						label += " · 每日离线处理"
					}
				}
				plans = append(plans, scheduleRow{b.ID, "wiki", b.Title, label, b.Revision, p.NextAt, p.OwnerRevision == u.Revision})
			}
			var j wikiJob
			if e = db.Where("book_id=? AND state IN ('queued','running')", b.ID).Limit(1).Find(&j).Error; e != nil {
				return nil, e
			}
			if j.ID != 0 {
				active = append(active, liveWork{j.ID, "wiki", b.Title, j.Phase, j.CreatedAt})
			}
		}
	}
	if u.Can("bi:report:view") {
		scoped := *r
		scoped.Actor = u.WithAction("bi:report:view")
		rows, e := a.reports(&scoped)
		if e != nil {
			return nil, e
		}
		for _, v := range rows.([]reportDTO) {
			if v.OwnerID != u.ID {
				continue
			}
			if v.Scheduled {
				label := map[string]string{"daily": "每日", "weekly": fmt.Sprintf("每周 %d", v.RunDay), "monthly": fmt.Sprintf("每月 %d 日", v.RunDay)}[v.Frequency]
				plans = append(plans, scheduleRow{v.ID, "report", v.Name, label + " " + v.RunTime, v.Revision, nil, u.Can("bi:report:run")})
			}
			var deliveries []store.Delivery
			if e = db.Select("id,status,created_at").Where("report_id=? AND status IN ('queued','running')", v.ID).Limit(128).Find(&deliveries).Error; e != nil {
				return nil, e
			}
			for _, d := range deliveries {
				active = append(active, liveWork{d.ID, "report", v.Name, d.Status, d.CreatedAt})
			}
		}
	}
	return obj{"plans": plans, "active": active}, nil
}
