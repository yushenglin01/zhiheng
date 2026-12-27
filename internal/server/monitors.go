package server

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/analytics"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type monitor struct {
	ID, DashboardID, OwnerID, Revision, Generation int64
	Metric, Policy, Schedule                       string
	AssigneeID                                     *int64
	AssigneeRevision, Version, Attempt             int64
	Enabled                                        bool
	NextRunAt                                      time.Time
	LeaseUntil, LastRunAt                          *time.Time
	LastError, LastKey, LastStatus                 string
	ActiveSince, AcknowledgedAt                    *time.Time
	TaskID                                         *int64
	CreatedAt, UpdatedAt                           time.Time
}

func (monitor) TableName() string { return "analytics_monitors" }

type monitorCheck struct {
	ID, MonitorID                                         int64
	Fingerprint, Sources, FromDay, ToDay, Status, Signals string
	Recovered                                             bool
	Mode, Dispatch                                        string
	TaskID                                                *int64
	CreatedAt                                             time.Time
}

func (monitorCheck) TableName() string { return "analytics_checks" }

type checkCard struct {
	ID        int64     `json:"id"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Status    string    `json:"status"`
	Signals   []string  `json:"signals"`
	Mode      string    `json:"mode"`
	Recovered bool      `json:"recovered"`
	Dispatch  string    `json:"dispatch,omitempty"`
	TaskID    *int64    `json:"taskId,omitempty"`
	Stage     string    `json:"stage,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
}
type monitorCard struct {
	DataTo         string            `json:"dataTo,omitempty"`
	Delays         []sourceDelay     `json:"delays,omitempty"`
	ID             int64             `json:"id"`
	DashboardID    int64             `json:"dashboardId"`
	Version        int64             `json:"version"`
	Enabled        bool              `json:"enabled"`
	Invalid        bool              `json:"invalid,omitempty"`
	Pending        bool              `json:"pending,omitempty"`
	Running        bool              `json:"running,omitempty"`
	Name           string            `json:"name,omitempty"`
	Title          string            `json:"title,omitempty"`
	Policy         *analytics.Policy `json:"policy,omitempty"`
	AssigneeID     *int64            `json:"assigneeId,omitempty"`
	Schedule       string            `json:"schedule"`
	NextRunAt      *time.Time        `json:"nextRunAt,omitempty"`
	LastRunAt      *time.Time        `json:"lastRunAt,omitempty"`
	LastError      string            `json:"lastError,omitempty"`
	LastStatus     string            `json:"lastStatus,omitempty"`
	Marker         string            `json:"marker,omitempty"`
	ActiveSince    *time.Time        `json:"activeSince,omitempty"`
	AcknowledgedAt *time.Time        `json:"acknowledgedAt,omitempty"`
	LastCheck      *checkCard        `json:"lastCheck,omitempty"`
	History        []checkCard       `json:"history"`
}

// A previously used threshold can become current again without creating a
// duplicate record. Keep that result separate from the chronological list.
func (m *monitorCard) addCheck(v monitorCheck, stage string) {
	signals := []string{}
	if v.Signals != "" {
		signals = strings.Split(v.Signals, ",")
	}
	c := checkCard{ID: v.ID, From: v.FromDay, To: v.ToDay, Status: v.Status, Signals: signals, Mode: v.Mode,
		Recovered: v.Recovered, Dispatch: v.Dispatch, TaskID: v.TaskID, Stage: stage, CreatedAt: v.CreatedAt}
	if m.Marker != "" && v.Fingerprint == m.Marker {
		m.LastCheck = &c
	}
	if len(m.History) < 10 {
		m.History = append(m.History, c)
	}
}

func monitorActions(assign bool) []string {
	actions := []string{"bi:report:view", "bi:report:run"}
	if assign {
		actions = append(actions, "task:task:view", "task:task:create", "task:task:review")
	}
	return actions
}
func (m monitor) request() (analysisRequest, error) {
	req := analysisRequest{Generation: m.Generation}
	if json.Unmarshal([]byte(m.Policy), &req.Policy) != nil || req.Policy.Metric != m.Metric {
		return req, core.Conflict
	}
	return req, nil
}
func (m monitor) key(p analytics.Plan) string {
	// A schedule change and a manual retry of the same observation do not
	// constitute new evidence. Include the threshold and intended recipient.
	raw := core.JSON([]any{m.Generation, m.Policy, m.AssigneeID, m.AssigneeRevision, p.From, p.To, p.Sources})
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}
func nextCheck(t time.Time, schedule string) time.Time {
	if schedule == "" {
		return t.Add(time.Minute)
	}
	at, e := time.Parse("15:04", schedule)
	if e != nil {
		return t.Add(time.Hour)
	}
	d := t.In(config.Shanghai)
	next := time.Date(d.Year(), d.Month(), d.Day(), at.Hour(), at.Minute(), 0, 0, config.Shanghai)
	if !next.After(t) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// Resolve a batch using one publication catalog. Invalidated definitions
// expose just enough metadata for their owner to pause or remove them.
func (a *App) monitors(r *request) (any, error) {
	if r.Token != nil || !r.Actor.Can("bi:card:view") {
		return nil, core.Denied
	}
	list := []monitorCard{}
	var rules []monitor
	q := mine(r.DB, r.Actor)
	countOnly := r.Query("attention") == "1"
	if countOnly {
		q = q.Where("enabled AND active_since IS NOT NULL AND acknowledged_at IS NULL")
	}
	if e := q.Order("id desc").Find(&rules).Error; e != nil {
		return nil, e
	}
	if len(rules) == 0 {
		if countOnly {
			return obj{"count": 0}, nil
		}
		return list, nil
	}
	var dashboards []personalDashboard
	dashboardIDs := make([]int64, len(rules))
	for i, m := range rules {
		dashboardIDs[i] = m.DashboardID
	}
	if e := mine(r.DB, r.Actor).Where("id IN ?", dashboardIDs).Find(&dashboards).Error; e != nil {
		return nil, e
	}
	rows := map[int64]personalDashboard{}
	plans := map[int64]analytics.Plan{}
	var refs []analytics.Ref
	for _, row := range dashboards {
		var p analytics.Plan
		if json.Unmarshal([]byte(row.Definition), &p) == nil && len(p.Sources) <= 4 {
			rows[row.ID], plans[row.ID] = row, p
			refs = append(refs, p.Sources...)
		}
	}
	catalog, e := readDashboardCatalog(r.DB, refs)
	if e != nil {
		return nil, e
	}
	var ids []int64
	byID := map[int64]int{}
	var checked []analytics.Source
	for _, m := range rules {
		c := monitorCard{ID: m.ID, DashboardID: m.DashboardID, Version: m.Version, Enabled: m.Enabled, Invalid: true, History: []checkCard{}}
		list = append(list, c)
		p, ok := plans[m.DashboardID]
		if !ok || rows[m.DashboardID].Generation != m.Generation {
			continue
		}
		u, err := analysisIdentity(r.Actor, len(p.Sources) > 1, monitorActions(m.AssigneeID != nil)...)
		if err != nil {
			continue
		}
		p, ss, err := resolveDashboard(u, rows[m.DashboardID], p, catalog)
		if err != nil {
			continue
		}
		bound, err := analytics.Bind(p, ss)
		if err != nil {
			continue
		}
		req, err := m.request()
		if err != nil {
			continue
		}
		metric, err := req.Policy.Validate(bound.Output)
		if err != nil {
			continue
		}
		c.Invalid = false
		c.DataTo = p.To
		if rows[m.DashboardID].Rolling {
			c.Delays = sourceDelays(ss, time.Now())
		}
		c.Title, c.Name, c.Policy = p.Title, metric.Name, &req.Policy
		c.Schedule, c.AssigneeID = m.Schedule, m.AssigneeID
		c.LastRunAt, c.LastError, c.LastStatus = m.LastRunAt, m.LastError, m.LastStatus
		c.ActiveSince, c.AcknowledgedAt, c.Marker = m.ActiveSince, m.AcknowledgedAt, m.LastKey
		c.Pending = m.key(p) != m.LastKey
		if m.Enabled {
			c.NextRunAt = &m.NextRunAt
			c.Running = m.LeaseUntil != nil && m.LeaseUntil.After(time.Now())
		}
		list[len(list)-1] = c
		ids = append(ids, m.ID)
		byID[m.ID] = len(list) - 1
		checked = append(checked, ss...)
	}
	if countOnly {
		if len(checked) > 0 {
			return obj{"count": len(ids)}, freshDashboard(r.DB, r.Actor, checked)
		}
		return obj{"count": 0}, store.Fresh(r.DB, r.Actor)
	}
	if len(ids) > 0 {
		var items []struct {
			Check monitorCheck `gorm:"embedded"`
			Stage string
		}
		// Both branches have an index. Read at most ten recent checks and
		// one exact match per rule, even after years of daily checks.
		if e = r.DB.Raw(`SELECT c.*,coalesce(t.stage,'') AS stage FROM analytics_monitors m
    CROSS JOIN LATERAL (
      (SELECT * FROM analytics_checks WHERE monitor_id=m.id ORDER BY id DESC LIMIT 10)
      UNION
      SELECT * FROM analytics_checks WHERE monitor_id=m.id AND fingerprint=m.last_key
    ) c
    LEFT JOIN tasks t ON t.id=c.task_id AND t.owner_id=m.owner_id
    WHERE m.id IN ? AND m.owner_id=? AND m.revision=? ORDER BY c.id DESC`, ids, r.Actor.ID, r.Actor.Revision).Scan(&items).Error; e != nil {
			return nil, e
		}
		for _, entry := range items {
			v := entry.Check
			idx, ok := byID[v.MonitorID]
			if !ok {
				continue
			}
			list[idx].addCheck(v, entry.Stage)
		}
	}
	if len(checked) > 0 {
		return list, freshDashboard(r.DB, r.Actor, checked)
	}
	return list, store.Fresh(r.DB, r.Actor)
}

// Recreate the short inbox briefing from the checked publication tuple.
// The feed itself stores only signal kinds, never historical KPI values.
func (a *App) monitorDigest(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var req struct {
		Version int64  `json:"version"`
		Marker  string `json:"marker"`
	}
	if err := r.BindJSON(&req); err != nil {
		return nil, err
	}
	var m monitor
	if err := mine(r.DB, r.Actor).First(&m, r.ID()).Error; err != nil {
		return nil, err
	}
	if !m.Enabled || req.Marker == "" || req.Marker != m.LastKey || req.Version != m.Version {
		return nil, core.Conflict
	}
	query, err := m.request()
	if err != nil {
		return nil, err
	}
	v, err := prepareAnalysis(r.DB, r.Actor, m.DashboardID, query, monitorActions(m.AssigneeID != nil)...)
	if err != nil {
		return nil, err
	}
	if m.key(v.Plan) != m.LastKey {
		return nil, core.Conflict
	}
	report, err := a.inspectPlan(r.Ctx(), r.DB, v, query.Policy)
	if err != nil {
		return nil, err
	}
	if report.Insight.Status != m.LastStatus {
		return nil, core.Conflict
	}
	var n int64
	if err = mine(r.DB, r.Actor).Model(&monitor{}).Where("id=? AND version=? AND last_key=? AND enabled", m.ID, m.Version, m.LastKey).Count(&n).Error; err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, core.Conflict
	}
	if err = freshAnalysis(r.DB, v, m.DashboardID, m.Generation); err != nil {
		return nil, err
	}
	return obj{"scope": report.Insight.Scope, "facts": report.Insight.Digest()}, r.Audit(r.DB, "monitor.digest", fmt.Sprint(m.ID))
}

func lockAnalysis(tx *gorm.DB, v analysisView, id, generation int64, assignee *core.Actor) error {
	// Same ordering as dashboard edits. Hold no row locks during Rill calls.
	users := []int64{v.User.ID}
	if assignee != nil {
		users = append(users, assignee.ID)
	}
	var actors []store.User
	share := clause.Locking{Strength: "SHARE"}
	if err := tx.Clauses(share).Select("id").Where("id IN ?", users).Order("id").Find(&actors).Error; err != nil {
		return err
	}
	if assignee != nil {
		if err := store.Fresh(tx, *assignee); err != nil {
			return err
		}
	}
	var d personalDashboard
	if err := mine(tx, v.User).Clauses(share).Select("id").Where("generation=?", generation).First(&d, id).Error; err != nil {
		return err
	}
	var ids []int64
	for _, s := range v.Sources {
		ids = append(ids, s.ID)
	}
	var sources []store.Source
	if err := tx.Clauses(share).Select("id,warn_hours,stop_hours").Where("id IN ?", ids).Order("id").Find(&sources).Error; err != nil {
		return err
	}
	// Configuration can change without a new publication. Fence the decision
	// to dispatch under the same source locks as version checks.
	if v.Rolling && assignee != nil {
		for _, src := range v.Sources {
			if !slices.ContainsFunc(sources, func(s store.Source) bool {
				return s.ID == src.ID && s.WarnHours == src.WarnHours && s.StopHours == src.StopHours
			}) {
				return core.Conflict
			}
		}
	}
	return freshAnalysis(tx, v, id, generation)
}

func (a *App) saveMonitor(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var q struct {
		analysisRequest
		Version    int64  `json:"version"`
		Schedule   string `json:"schedule"`
		AssigneeID int64  `json:"assigneeId"`
	}
	if err := r.BindJSON(&q); err != nil {
		return nil, err
	}
	if q.Schedule != "" {
		if _, err := time.Parse("15:04", q.Schedule); err != nil || len(q.Schedule) != 5 {
			return nil, core.Bad("请选择北京时间的每日检查时刻")
		}
	}
	if q.Version < 0 || len(q.Sources) < 1 || q.AssigneeID < 0 {
		return nil, core.Conflict
	}
	code := "bi:report:create"
	if q.Version > 0 {
		code = "bi:report:update"
	}
	actions := append(monitorActions(q.AssigneeID > 0), code)
	v, e := prepareAnalysis(r.DB, r.Actor, r.ID(), q.analysisRequest, actions...)
	if e != nil {
		return nil, e
	}
	var recipient *core.Actor
	m := monitor{OwnerID: r.Actor.ID, Revision: r.Actor.Revision, DashboardID: r.ID(), Generation: q.Generation, Version: q.Version + 1,
		Metric: q.Policy.Metric, Policy: core.JSON(q.Policy), Schedule: q.Schedule, Enabled: true, NextRunAt: time.Now()}
	if q.AssigneeID > 0 {
		recipient, e = monitorRecipient(r.DB, v.User, v.Plan, q.AssigneeID, 0)
		if e != nil {
			return nil, e
		}
		m.AssigneeID, m.AssigneeRevision = &recipient.ID, recipient.Revision
	}
	e = r.DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAnalysis(tx, v, m.DashboardID, m.Generation, recipient); err != nil {
			return err
		}
		if q.Version == 0 {
			if err := tx.Create(&m).Error; err != nil {
				return err
			}
		} else {
			var old monitor
			if err := mine(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).Where("dashboard_id=? AND metric=? AND version=?", m.DashboardID, m.Metric, q.Version).First(&old).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return core.Conflict
				}
				return err
			}
			m.ID, m.CreatedAt, m.Attempt = old.ID, old.CreatedAt, old.Attempt
			if m.key(v.Plan) == old.key(v.Plan) {
				m.LastKey, m.LastStatus, m.LastRunAt = old.LastKey, old.LastStatus, old.LastRunAt
				m.ActiveSince, m.AcknowledgedAt, m.TaskID = old.ActiveSince, old.AcknowledgedAt, old.TaskID
			}
			if err := tx.Model(&old).Select("*").Omit("id", "created_at").Updates(&m).Error; err != nil {
				return err
			}
		}
		return r.Audit(tx, "monitor.save", fmt.Sprintf("#%d v%d", m.ID, m.Version))
	})
	return obj{"id": m.ID, "version": m.Version}, e
}

func (a *App) controlMonitor(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	var q struct {
		Version int64  `json:"version"`
		Action  string `json:"action"`
		Marker  string `json:"marker"`
	}
	if err := r.BindJSON(&q); err != nil {
		return nil, err
	}
	if q.Action == "run" {
		if !r.Actor.Can("bi:report:run") {
			return nil, core.Denied
		}
		if !a.limiter.Take("monitor.run:"+r.Actor.Login, 12, time.Minute) {
			return nil, core.Fail(429, "检查过于频繁，请稍后重试")
		}
		m, err := claimMonitor(r.DB, &r.Actor, r.ID(), q.Version)
		if err != nil {
			return nil, err
		}
		if err = a.runMonitor(r.Ctx(), m, "manual"); err != nil {
			return nil, err
		}
		return obj{"ok": true}, r.Audit(r.DB, "monitor.run", fmt.Sprint(r.ID()))
	}
	if !r.Actor.Can("bi:report:update") || !slices.Contains([]string{"pause", "resume", "ack", "remove"}, q.Action) {
		return nil, core.Denied
	}
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		var m monitor
		if e := mine(tx, r.Actor).Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, r.ID()).Error; e != nil {
			return e
		}
		if q.Version != m.Version {
			return core.Conflict
		}
		fields := obj{"version": m.Version + 1, "lease_until": nil}
		switch q.Action {
		case "pause":
			fields["enabled"] = false
		case "resume":
			req, e := m.request()
			if e != nil {
				return e
			}
			v, e := prepareAnalysis(tx, r.Actor, m.DashboardID, req, monitorActions(m.AssigneeID != nil)...)
			if e != nil {
				return e
			}
			if m.AssigneeID != nil {
				if _, e = monitorRecipient(tx, v.User, v.Plan, *m.AssigneeID, m.AssigneeRevision); e != nil {
					return e
				}
			}
			fields["enabled"], fields["next_run_at"], fields["last_error"] = true, time.Now(), ""
		case "ack":
			if q.Marker == "" || m.LastKey != q.Marker || m.ActiveSince == nil || m.AcknowledgedAt != nil || m.LeaseUntil != nil && m.LeaseUntil.After(time.Now()) {
				return core.Conflict
			}
			fields["acknowledged_at"] = time.Now()
		}
		if q.Action == "remove" {
			if e := tx.Delete(&m).Error; e != nil {
				return e
			}
		} else if e := tx.Model(&m).Updates(fields).Error; e != nil {
			return e
		}
		return r.Audit(tx, "monitor."+q.Action, fmt.Sprint(m.ID))
	})
	return obj{"ok": true}, err
}
