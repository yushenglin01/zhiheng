package server

import (
	"fmt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
)

// The stream sends replaceable snapshots. A reconnect always receives current
// state. Only the final validated result is durable and fetched via /runs/:id.
func (a *App) watchRun(r *request) (any, error) {
	if !a.limiter.Take("stream:"+r.Actor.Login, 90, time.Minute) {
		return nil, core.Fail(429, "事件连接过于频繁")
	}
	var slot [2]int64
	for i := 1; i <= 3; i++ {
		k := [2]int64{r.Actor.ID, int64(i)}
		if _, busy := a.streams.LoadOrStore(k, true); !busy {
			slot = k
			break
		}
	}
	if slot[1] == 0 {
		return nil, core.Fail(429, "请关闭其他实时对话后重试")
	}
	defer a.streams.Delete(slot)
	select {
	case a.streamSlots <- struct{}{}:
		defer func() { <-a.streamSlots }()
	default:
		return nil, core.Fail(429, "实时连接已满")
	}
	raw, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	var prior string
	deadline := time.Now().Add(45 * time.Second)
	ping := time.Now()
	for {
		current, e := a.currentSession(r.DB, raw)
		var d AgentRun
		if e == nil && (current.ID != r.Actor.ID || current.Revision != r.Actor.Revision) {
			e = core.Denied
		}
		if e == nil {
			e = r.DB.Where("flow_run_id IS NULL AND board_id IS NULL AND user_id=? AND user_revision=?", r.Actor.ID, r.Actor.Revision).First(&d, r.ID()).Error
		}
		if e == nil {
			_, _, e = a.authorizeRun(r.DB, r.Actor, d)
		}
		if e != nil {
			if !r.Writer.Written() {
				return nil, e
			}
			fmt.Fprint(r.Writer, "event: expired\ndata: {}\n\n")
			r.Writer.Flush()
			return nil, nil
		}
		if !r.Writer.Written() {
			r.Header("Content-Type", "text/event-stream; charset=utf-8")
			r.Header("X-Accel-Buffering", "no")
		}
		snapshot := obj{"id": d.ID, "state": d.State, "phase": d.Phase, "switched": d.Switched}
		if d.State == "running" && (d.Kind == "chat" || d.Kind == "tool") {
			if partial, ok := a.drafts.Load(d.ID); ok {
				snapshot["draft"] = partial
			}
		}
		payload := core.JSON(snapshot)
		if payload != prior || time.Since(ping) > 8*time.Second {
			if _, e := fmt.Fprintf(r.Writer, "id: %d\nevent: progress\ndata: %s\n\n", time.Now().UnixNano(), payload); e != nil {
				return nil, nil
			}
			r.Writer.Flush()
			prior = payload
			ping = time.Now()
		}
		delay := 350 * time.Millisecond
		switch d.State {
		case "pending":
			delay = 1800 * time.Millisecond
		case "running":
			if d.Kind == "chat" {
				delay = 150 * time.Millisecond
			}
		case "queued":
		default:
			return nil, nil
		}
		if time.Now().After(deadline) {
			return nil, nil
		}
		select {
		case <-r.Ctx().Done():
			return nil, nil
		case <-time.After(delay):
		}
	}
}

func filterEmployees(q *gorm.DB, u core.Actor, code, column string) *gorm.DB {
	ids := []int64{}
	unrestricted := false
	for _, g := range u.Access.Grants {
		if !g.Has(code) {
			continue
		}
		if g.Agents == nil {
			unrestricted = true
			break
		}
		ids = append(ids, g.Agents...)
	}
	if !unrestricted {
		q = q.Where(column+" IN ?", ids)
	}
	if limits := u.Access.Limits.Agents; limits != nil {
		q = q.Where(column+" IN ?", limits)
	}
	return q
}

type serviceStat struct {
	Incomplete  int64  `json:"incomplete"`
	Service     string `json:"service"`
	Calls       int64  `json:"calls"`
	Errors      int64  `json:"errors"`
	Input       int64  `json:"input"`
	Output      int64  `json:"output"`
	Measured    int64  `json:"measured"`
	Latency     int64  `json:"latency"`
	Quota       int    `json:"quota"`
	OutputQuota int64  `json:"outputQuota"`
	Held        int64  `json:"held"`
	InputCount  int64  `json:"inputCount"`
	OutputCount int64  `json:"outputCount"`
	Cooldown    int64  `json:"cooldown"`
}
type dayStat struct {
	Day       string `json:"day"`
	Total     int64  `json:"total"`
	Completed int64  `json:"completed"`
	Failed    int64  `json:"failed"`
	Switched  int64  `json:"switched"`
}
type activeExecution struct {
	StopRequestedAt *time.Time `json:"stopRequestedAt,omitempty"`
	CanTrace        bool       `json:"canTrace"`
	ID              int64      `json:"id"`
	AgentID         int64      `json:"agentId"`
	AgentName       string     `json:"agentName"`
	SkillName       string     `json:"skillName"`
	ModelName       string     `json:"modelName"`
	Phase           string     `json:"phase"`
	State           string     `json:"state"`
	CreatedAt       time.Time  `json:"createdAt"`
	CanStop         bool       `json:"canStop"`
}

func (a *App) runtime(r *request) (any, error) {
	const view = "ai:runtime:view"
	today := startDay(time.Now())
	since := today.AddDate(0, 0, -6)
	active := []activeExecution{}
	runs := func() *gorm.DB {
		return filterEmployees(r.DB.Table("ai_runs").Where("NOT flow_wait"), r.Actor, view, "agent_id")
	}
	if e := runs().Select("id,agent_id,agent_name,skill_name,model_name,phase,state,created_at,stop_requested_at").Where("state IN ('running','pending','queued')").Order("CASE state WHEN 'running' THEN 1 WHEN 'queued' THEN 2 ELSE 3 END,id").Limit(100).Scan(&active).Error; e != nil {
		return nil, e
	}
	for i, x := range active {
		active[i].CanTrace = agentAllowed(r.Actor, x.AgentID, "ai:runtime:trace")
		active[i].CanStop = x.StopRequestedAt == nil && agentAllowed(r.Actor, x.AgentID, "ai:runtime:cancel")
	}
	var days []dayStat
	if e := runs().Select(`to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD') AS day,count(*) AS total,
 count(*) FILTER (WHERE state='succeeded') AS completed,
 count(*) FILTER (WHERE state IN ('failed','expired','denied')) AS failed,
 count(*) FILTER (WHERE switched) AS switched`).Where("created_at>=?", since).Group("day").Order("day").Scan(&days).Error; e != nil {
		return nil, e
	}
	byDay := map[string]dayStat{}
	for _, d := range days {
		byDay[d.Day] = d
	}
	days = []dayStat{}
	for i := 0; i < 7; i++ {
		k := since.AddDate(0, 0, i).Format(time.DateOnly)
		v := byDay[k]
		v.Day = k
		days = append(days, v)
	}
	services := []serviceStat{}
	q := filterEmployees(r.DB.Table("ai_usage"), r.Actor, view, "agent_id")
	if e := q.Select(`service,count(*) AS calls, count(*) FILTER(WHERE state IN ('error','interrupted')) AS errors,
 coalesce(sum(input_tokens),0) AS input,coalesce(sum(output_tokens),0) AS output,
 count(*) FILTER(WHERE input_tokens IS NOT NULL OR output_tokens IS NOT NULL) AS measured,
 count(*) FILTER(WHERE input_tokens IS NULL OR output_tokens IS NULL) AS incomplete,
 count(input_tokens) AS input_count,count(output_tokens) AS output_count,
 coalesce(sum(output_reserved) FILTER(WHERE output_tokens IS NULL),0) AS held,
 coalesce(round(avg(elapsed_ms) FILTER(WHERE state NOT IN ('running','interrupted'))),0) AS latency`).Where("created_at>=?", today).Group("service").Order("calls DESC,service").Scan(&services).Error; e != nil {
		return nil, e
	}
	for i, v := range services {
		cfg, _ := a.services().Provider(v.Service)
		services[i].Quota = cfg.DailyRequests
		services[i].OutputQuota = cfg.DailyOutputTokens
		services[i].Cooldown = a.healthFor(v.Service).cooldown()
	}
	recent := []activeExecution{}
	if r.Actor.Can("ai:runtime:trace") {
		if e := filterEmployees(r.DB.Table("ai_runs"), r.Actor, "ai:runtime:trace", "agent_id").Select("id,agent_id,agent_name,skill_name,model_name,phase,state,created_at").Where("ended_at IS NOT NULL").Order("ended_at DESC,id DESC").Limit(40).Scan(&recent).Error; e != nil {
			return nil, e
		}
	}
	return obj{"days": days, "recent": recent, "services": services, "active": active, "checkedAt": time.Now().In(config.Shanghai)}, nil
}
func (a *App) stopExecution(r *request) (any, error) {
	var p struct {
		Reason string `json:"reason"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Reason, 160) {
		return nil, core.Bad("请填写终止原因，最多 160 字")
	}
	err := r.manage(func(tx *gorm.DB) error {
		var d AgentRun
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&d, r.ID()).Error; e != nil {
			return e
		}
		if !agentAllowed(r.Actor, d.AgentID, "ai:runtime:cancel") {
			return core.Denied
		}
		if d.State != "running" && d.State != "pending" && d.State != "queued" {
			return core.Conflict
		}
		if d.StopRequestedAt != nil {
			return core.Conflict
		}
		updates := obj{"stop_requested_at": time.Now(), "detail": "管理员请求停止 · " + p.Reason, "phase": "正在停止"}
		if d.State != "running" {
			updates["state"] = "cancelled"
			updates["ended_at"] = time.Now()
			updates["phase"] = "已停止"
		}
		if e := tx.Model(&d).Updates(updates).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.run.stop", fmt.Sprintf("%s · #%d", d.AgentName, d.ID))
	})
	if err == nil {
		a.abortRun(r.ID())
	}
	return obj{"ok": true}, err
}
