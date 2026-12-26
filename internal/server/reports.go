package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/access"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type reportDTO struct {
	store.Report
	Definition core.Plan           `json:"query"`
	Layout     *agent.ReportLayout `json:"layout,omitempty"`
	Targets    []int64             `json:"targets"`
}

func reportView(rep store.Report) (reportDTO, error) {
	x := reportDTO{Report: rep}
	var saved savedQuery
	if err := json.Unmarshal([]byte(rep.Plan), &saved); err != nil {
		return x, err
	}
	x.Definition, x.Layout = saved.Plan, saved.Layout
	return x, json.Unmarshal([]byte(rep.Recipients), &x.Targets)
}
func hasHiddenGroup(layout *agent.ReportLayout, s core.Spec) bool {
	if layout == nil {
		return false
	}
	return slices.ContainsFunc(layout.More, func(key string) bool {
		_, ok := s.Dimension(key)
		return key != "day" && !ok
	})
}
func ownReports(q *gorm.DB, u core.Actor) *gorm.DB {
	if u.Admin() {
		return q
	}
	return q.Where("owner_id=?", u.ID)
}
func (a *App) reports(r *request) (any, error) {
	list := []store.Report{}
	if e := ownReports(r.DB, r.Actor).Order("updated_at desc").Find(&list).Error; e != nil {
		return nil, e
	}
	catalog, _, err := visibleCatalog(r.DB, r.Actor)
	if err != nil {
		return nil, err
	}
	out := []reportDTO{}
	for _, rep := range list {
		v, e := reportView(rep)
		if e != nil {
			return nil, e
		}
		if !r.Actor.Admin() {
			p := v.Definition
			p.From, p.To = reportPeriod(today(), rep.WindowMode, rep.Days)
			if p.Check(catalog[rep.SourceID]) != nil || hasHiddenGroup(v.Layout, catalog[rep.SourceID]) {
				continue
			}
		}
		out = append(out, v)
	}
	return out, nil
}
func canDeliver(actor, target core.Actor) bool {
	if !actor.Can("bi:report:view") || !target.Can("bi:report:view") {
		return false
	}
	return actor.Admin() || target.ID == actor.ID || actor.Can("bi:report:send") && target.Dept == actor.Dept && !target.Admin()
}

// Recheck the actual definition before a manual action changes the queue.
// Delivery still binds the owner and each recipient again at execution time.
func authorizeReport(tx *gorm.DB, u core.Actor, rep store.Report, day string) error {
	v, err := reportView(rep)
	if err != nil {
		return err
	}
	p := v.Definition
	p.From, p.To = reportPeriod(day, rep.WindowMode, rep.Days)
	current, e := loadActive(tx, p.Source, u)
	if e != nil {
		return e
	}
	if err = bindReport(current.raw, u, p, v.Layout); err != nil {
		return err
	}
	if u.Action == "bi:report:run" && (len(v.Targets) > 1 || len(v.Targets) == 1 && v.Targets[0] != u.ID) {
		err = bindReport(current.raw, u.WithAction("bi:report:send"), p, v.Layout)
	}
	return err
}
func reportWindow(day string, count int) (string, string) {
	dt, _ := time.Parse(time.DateOnly, day)
	return dt.AddDate(0, 0, -count).Format(time.DateOnly), dt.AddDate(0, 0, -1).Format(time.DateOnly)
}
func reportPeriod(day, mode string, days int) (string, string) {
	dt, _ := time.Parse(time.DateOnly, day)
	switch mode {
	case "previous_week":
		monday := dt.AddDate(0, 0, -(int(dt.Weekday())+6)%7)
		return monday.AddDate(0, 0, -7).Format(time.DateOnly), monday.AddDate(0, 0, -1).Format(time.DateOnly)
	case "previous_month":
		first := dt.AddDate(0, 0, 1-dt.Day())
		return first.AddDate(0, -1, 0).Format(time.DateOnly), first.AddDate(0, 0, -1).Format(time.DateOnly)
	}
	return reportWindow(day, days)
}

func validCalendar(frequency string, day int, mode string) bool {
	if mode != "rolling" && mode != "previous_week" && mode != "previous_month" {
		return false
	}
	return frequency == "daily" && day == 0 || frequency == "weekly" && day >= 1 && day <= 7 || frequency == "monthly" && day >= 1 && day <= 31
}

func (a *App) saveReport(r *request) (any, error) {
	var p struct {
		Name       string              `json:"name"`
		Plan       core.Plan           `json:"query"`
		Layout     *agent.ReportLayout `json:"layout"`
		Version    int64               `json:"version"`
		Targets    []int64             `json:"targets"`
		Days       int                 `json:"days"`
		Scheduled  bool                `json:"scheduled"`
		RunTime    string              `json:"runTime"`
		Frequency  string              `json:"frequency"`
		RunDay     int                 `json:"runDay"`
		WindowMode string              `json:"windowMode"`
		Revision   int64               `json:"revision"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Name, 60) || p.Days < 1 || p.Days > 366 || len(p.Targets) < 1 || len(p.Targets) > 100 {
		return nil, core.Bad("请检查报表名称、周期和收件人")
	}
	if _, e := time.Parse("15:04", p.RunTime); e != nil || len(p.RunTime) != 5 {
		return nil, core.Bad("请设置北京时间 HH:MM")
	}
	if p.Frequency == "" {
		p.Frequency = "daily"
	}
	if p.WindowMode == "" {
		p.WindowMode = "rolling"
	}
	if !validCalendar(p.Frequency, p.RunDay, p.WindowMode) {
		return nil, core.Bad("请检查报表生成频率、日期和统计周期")
	}
	sortIDs := slices.Clone(p.Targets)
	slices.Sort(sortIDs)
	p.Targets = slices.Compact(sortIDs)
	if p.Targets[0] < 1 {
		return nil, core.Bad("请选择有效成员")
	}
	p.Plan.From, p.Plan.To = reportPeriod(today(), p.WindowMode, p.Days)
	var rep store.Report
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		if r.Request.Method == "PUT" {
			if e := ownReports(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&rep, r.ID()).Error; e != nil {
				return e
			}
			if rep.Revision != p.Revision {
				return core.Conflict
			}
			if rep.OwnerID != r.Actor.ID && !r.Actor.Admin() {
				return core.Denied
			}
		}
		v, e := loadActive(tx, p.Plan.Source, r.Actor)
		if e != nil {
			return e
		}
		if e = p.Plan.Check(v.spec); e != nil {
			return e
		}
		if p.Version != 0 && p.Version != v.release.ID {
			return core.Conflict
		}
		if err := bindReport(v.raw, r.Actor, p.Plan, p.Layout); err != nil {
			return err
		}
		if len(p.Targets) > 1 || p.Targets[0] != r.Actor.ID {
			if err := bindReport(v.raw, r.Actor.WithAction("bi:report:send"), p.Plan, p.Layout); err != nil {
				return core.Bad("没有分发此报表的权限")
			}
		}
		var users []store.User
		if e = tx.Find(&users, p.Targets).Error; e != nil {
			return e
		}
		if len(users) != len(p.Targets) {
			return core.Bad("收件人不完整")
		}
		for _, u := range users {
			if e := access.Resolve(tx, &u.Actor); e != nil {
				return core.Bad("收件人未激活或角色不可用")
			}
			err := bindReport(v.raw, u.Actor.WithAction("bi:report:view"), p.Plan, p.Layout)
			if !canDeliver(r.Actor, u.Actor) || err != nil {
				return core.Bad("收件人未激活、跨部门或无此报表权限")
			}
		}
		rep.Name = p.Name
		rep.SourceID = p.Plan.Source
		rep.Plan = core.JSON(savedQuery{Plan: p.Plan, Layout: p.Layout})
		rep.Days = p.Days
		rep.Scheduled = p.Scheduled
		rep.RunTime = p.RunTime
		rep.Frequency, rep.RunDay, rep.WindowMode = p.Frequency, p.RunDay, p.WindowMode
		rep.OwnerID = r.Actor.ID
		rep.Recipients = core.JSON(p.Targets)
		rep.Revision++
		rep.LastDate = ""
		if e = tx.Save(&rep).Error; e != nil {
			return e
		}
		return r.Audit(tx, "report.save", p.Name)
	})
	return rep, err
}
func enqueueReport(tx *gorm.DB, rep store.Report, day string) (int, error) {
	v, e := reportView(rep)
	if e != nil {
		return 0, e
	}
	n := 0
	for _, id := range v.Targets {
		var u store.User
		if e = tx.First(&u, id).Error; e != nil {
			return n, e
		}
		d := store.Delivery{ReportID: rep.ID, UserID: id, UserRevision: u.Revision, Revision: rep.Revision, Day: day, Status: "queued"}
		rs := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&d)
		if rs.Error != nil {
			return n, rs.Error
		}
		n += int(rs.RowsAffected)
	}
	if e = tx.Model(&rep).Update("last_date", day).Error; e != nil {
		return n, e
	}
	return n, nil
}
func (a *App) runReport(r *request) (any, error) {
	added := 0
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		var rep store.Report
		if e := ownReports(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&rep, r.ID()).Error; e != nil {
			return e
		}
		var e error
		if e = store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		day := today()
		if e = authorizeReport(tx, r.Actor, rep, day); e != nil {
			return e
		}
		if added, e = enqueueReport(tx, rep, day); e != nil {
			return e
		}
		return r.Audit(tx, "report.run", fmt.Sprintf("%s · %d", rep.Name, added))
	})
	return obj{"added": added}, err
}
func (a *App) scheduleReports(ctx context.Context) error {
	now := time.Now().In(config.Shanghai)
	day := now.Format(time.DateOnly)
	weekday := (int(now.Weekday())+6)%7 + 1
	lastDay := time.Date(now.Year(), now.Month()+1, 0, 0, 0, 0, 0, now.Location()).Day()
	return a.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var reps []store.Report
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where(`scheduled AND run_time<=? AND last_date<?
        AND (frequency='daily' OR (frequency='weekly' AND run_day=?)
          OR (frequency='monthly' AND LEAST(run_day,?)=?))`, now.Format("15:04"), day, weekday, lastDay, now.Day()).Order("run_time, id").Limit(20).Find(&reps).Error; e != nil {
			return e
		}
		for _, rep := range reps {
			if _, e := enqueueReport(tx, rep, day); e != nil {
				return e
			}
		}
		return nil
	})
}
func (a *App) deliveries(r *request) (any, error) {
	var list []struct {
		store.Delivery
		Name      string `json:"name"`
		Recipient string `json:"recipient"`
	}
	q := r.DB.Table("deliveries d").Select("d.id,d.report_id,d.revision,d.user_id,d.day,d.status,d.attempts,d.retry_at,d.detail,d.created_at,d.updated_at,r.name,u.name AS recipient").Joins("JOIN reports r ON r.id=d.report_id JOIN users u ON u.id=d.user_id")
	if !r.Actor.Admin() || r.Query("all") != "1" {
		_, ids, err := visibleCatalog(r.DB, r.Actor)
		if err != nil {
			return nil, err
		}
		q = q.Where("d.user_id=? AND d.user_revision=? AND r.source_id IN ? AND r.recipients::jsonb @> to_jsonb(ARRAY[?::bigint])", r.Actor.ID, r.Actor.Revision, ids, r.Actor.ID)
	}
	if e := q.Order("d.id DESC").Limit(100).Scan(&list).Error; e != nil {
		return nil, e
	}
	if list == nil {
		return []obj{}, nil
	}
	return list, nil
}
func (a *App) delivery(r *request) (any, error) {
	var d store.Delivery
	if e := r.DB.Where("user_id=? AND user_revision=? AND status='done'", r.Actor.ID, r.Actor.Revision).First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	var out reportResult
	decoder := json.NewDecoder(strings.NewReader(d.Result))
	decoder.UseNumber()
	if e := decoder.Decode(&out); e != nil {
		return nil, e
	}
	current, e := loadActive(r.DB, out.Plan.Source, r.Actor)
	if e != nil {
		return nil, e
	}
	var former store.Release
	if e = r.DB.First(&former, out.Version).Error; e != nil {
		return nil, e
	}
	if err := bindReport(current.raw, r.Actor, out.Plan, out.Layout); err != nil || former.Spec != current.release.Spec {
		return nil, core.Fail(403, "指标权限或定义已改变，请重新生成报表")
	}
	var rep store.Report
	if e = r.DB.First(&rep, d.ReportID).Error; e != nil {
		return nil, e
	}
	dto, e := reportView(rep)
	if e != nil {
		return nil, e
	}
	if !slices.Contains(dto.Targets, r.Actor.ID) {
		return nil, core.Denied
	}
	if e = r.Audit(r.DB, "delivery.read", fmt.Sprint(d.ID)); e != nil {
		return nil, e
	}
	if out.Layout != nil {
		out.Changes = reportChanges(out)
		out.Insights = reportInsights(out, current.spec.Dimensions...)
	}
	return out, freshQuery(r.DB, r.Actor, out.Plan.Source, current.release.ID)
}
func (a *App) retry(r *request) (any, error) {
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		q := tx.Model(&store.Delivery{}).Where("id=? AND status='failed'", r.ID())
		if !r.Actor.Admin() {
			q = q.Where("user_id=? AND user_revision=?", r.Actor.ID, r.Actor.Revision)
		}
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		var d store.Delivery
		if e := q.Session(&gorm.Session{}).Clauses(clause.Locking{Strength: "UPDATE"}).First(&d).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return core.Conflict
			}
			return e
		}
		var rep store.Report
		if e := tx.First(&rep, d.ReportID).Error; e != nil {
			return e
		}
		if d.Revision != rep.Revision {
			return core.Conflict
		}
		if e := authorizeReport(tx, r.Actor, rep, d.Day); e != nil {
			return e
		}
		res := q.Updates(map[string]any{"status": "queued", "retry_at": nil, "attempts": 0, "detail": ""})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "delivery.retry", fmt.Sprint(r.ID()))
	})
}
func hasDataOn(result core.Result, day string) bool {
	for _, r := range result.Rows {
		if r["day"] != day {
			continue
		}
		for _, m := range result.Metrics {
			if r[m.Key] != nil {
				return true
			}
		}
	}
	return false
}
func (a *App) deliverNext(ctx context.Context) error {
	db := a.DB.WithContext(ctx)
	var d store.Delivery
	if e := db.Transaction(func(tx *gorm.DB) error {
		e := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("status='queued' AND (retry_at IS NULL OR retry_at<=now())").Order("id").First(&d).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		d.Status = "running"
		d.Attempts++
		d.RetryAt = nil
		return tx.Save(&d).Error
	}); e != nil || d.ID == 0 {
		return e
	}
	var rep store.Report
	var creator, user store.User
	if e := db.First(&rep, d.ReportID).Error; e != nil {
		return e
	}
	if e := db.First(&creator, rep.OwnerID).Error; e != nil {
		return e
	}
	if e := db.First(&user, d.UserID).Error; e != nil {
		return e
	}
	v, e := reportView(rep)
	if e != nil {
		return e
	}
	p := v.Definition
	p.From, p.To = reportPeriod(d.Day, rep.WindowMode, rep.Days)
	if access.Resolve(db, &creator.Actor) != nil || access.Resolve(db, &user.Actor) != nil {
		e = core.Denied
	}
	creator.Action = "bi:report:create"
	if !creator.Can(creator.Action) {
		creator.Action = "bi:report:update"
	}
	user.Action = "bi:report:view"
	if d.Revision != rep.Revision || user.Revision != d.UserRevision || !canDeliver(creator.Actor, user.Actor) || !slices.Contains(v.Targets, user.ID) {
		e = core.Denied
	}
	var result reportResult
	if e == nil {
		var live current
		live, e = loadActive(db, p.Source, creator.Actor)
		if e == nil {
			e = bindReport(live.raw, creator.Actor, p, v.Layout)
			if e == nil && creator.ID != user.ID {
				e = bindReport(live.raw, creator.Actor.WithAction("bi:report:send"), p, v.Layout)
			}
		}
		if e == nil && live.release.EndDay < p.To {
			e = core.Fail(409, "数据尚未更新至报表日期，等待刷新")
		}
		if e == nil {
			result, e = a.runReportSections(ctx, user.Actor, live, p, v.Layout)
		}
		if e == nil && result.Limited {
			e = core.Bad("结果超过 500 行，请调整报表分组")
		}
		// A late department or filtered partition may be missing even though
		// another department has already advanced the global high-water mark.
		if e == nil {
			days := result.Result
			if p.Group != "day" {
				check := p
				check.From, check.Group = p.To, "day"
				days, e = a.execute(ctx, user.Actor, check, live.release.ID)
			}
			if e == nil && !hasDataOn(days, p.To) {
				e = core.Fail(409, "当前收件人的筛选范围尚无截止日数据，等待刷新")
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var actual store.Report
		if er := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&actual, rep.ID).Error; er != nil {
			return er
		}
		if actual.Revision != rep.Revision || store.Fresh(tx, creator.Actor) != nil || store.Fresh(tx, user.Actor) != nil {
			e = core.Denied
		}
		if e == nil {
			e = freshQuery(tx, user.Actor, p.Source, result.Version)
		}
		d.Detail = ""
		d.Result = ""
		if e == nil {
			d.Status = "done"
			d.Result = core.JSON(result)
		} else {
			code, detail := core.Public(e)
			d.Detail = detail
			d.Status = "failed"
			if code == 403 || code == 404 {
				d.Status = "denied"
			} else if d.Attempts < 4 && (code == 409 || code == 429 || code >= 500) {
				d.Status = "queued"
				n := time.Now().Add(time.Duration(d.Attempts*d.Attempts) * time.Minute)
				d.RetryAt = &n
			}
		}
		if er := tx.Save(&d).Error; er != nil {
			return er
		}
		return store.Audit(tx, user.Actor, "report.delivery", fmt.Sprintf("%s #%d", rep.Name, d.ID), d.Status, "worker")
	})
}
