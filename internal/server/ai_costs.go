package server

import (
	"context"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"slices"
	"time"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func (a *App) costRoutes(g *gin.RouterGroup) {
	g.POST("/providers/:alias/discover", a.wrap("ai:model:test", a.discoverModels))
	g.PUT("/providers/:alias/price", a.wrap("ai:model:pricing", a.setPrice))
	g.GET("/costs", a.wrap("ai:runtime:cost", a.costs))
	g.GET("/runs/:id/events", a.wrap("ai:agent:run|ai:run:view", a.runEvents))
	g.GET("/runtime/:id/events", a.wrap("ai:runtime:trace", a.executionEvents))
}

type tariff struct {
	Service    string    `json:"-" gorm:"primaryKey"`
	Revision   int64     `json:"revision"`
	Enabled    bool      `json:"enabled"`
	InputRate  int64     `json:"inputRate"`
	OutputRate int64     `json:"outputRate"`
	UpdatedAt  time.Time `json:"-"`
}

func (tariff) TableName() string { return "ai_tariffs" }
func (a *App) setPrice(r *request) (any, error) {
	var v tariff
	if e := r.BindJSON(&v); e != nil {
		return nil, e
	}
	v.Service = r.Param("alias")
	if _, ok := a.services().Provider(v.Service); !ok || v.Service == "local" || min(v.InputRate, v.OutputRate) < 0 || max(v.InputRate, v.OutputRate) > 100000000 {
		return nil, core.Bad("请确认已登记的服务和每百万 Token 的单价，单位为分")
	}
	err := r.manage(func(tx *gorm.DB) error {
		var old tariff
		if e := tx.Where("service=?", v.Service).Limit(1).Find(&old).Error; e != nil {
			return e
		}
		if v.Revision != old.Revision {
			return core.Conflict
		}
		v.Revision++
		if e := tx.Save(&v).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.model.price", fmt.Sprintf("%s · v%d · %t · 输入 %d / 输出 %d 分每百万", v.Service, v.Revision, v.Enabled, v.InputRate, v.OutputRate))
	})
	return v, err
}
func (a *App) discoverModels(r *request) (any, error) {
	alias := r.Param("alias")
	p, ok := a.services().Provider(alias)
	if !ok || !p.Discover {
		return nil, core.Denied
	}
	if !a.limiter.Take("ai-discovery:"+r.Actor.Login, 10, time.Minute) {
		return nil, core.Fail(429, "模型发现过于频繁")
	}
	ctx, cancel := context.WithTimeout(r.Ctx(), 10*time.Second)
	defer cancel()
	items, err := agent.Discover(ctx, p)
	if e := r.Audit(r.DB, "ai.model.discover", fmt.Sprintf("%s · %d", alias, len(items))); e != nil {
		return nil, e
	}
	return items, err
}

// Integer prices are fen per million tokens. Sum at full precision before
// converting to CNY. Missing usage or tariff is not a measured zero.
const costExpr = "(input_tokens::numeric*input_rate + output_tokens::numeric*output_rate)"

type costRow struct {
	Day      string `json:"day"`
	Service  string `json:"service"`
	Model    string `json:"model"`
	Protocol string `json:"protocol"`
	Calls    int64  `json:"calls"`
	Input    int64  `json:"input"`
	Output   int64  `json:"output"`
	Billed   int64  `json:"billed"`
	Failed   int64  `json:"failed"`
	Amount   string `json:"amount"`
}

func (a *App) costs(r *request) (any, error) {
	from, to := r.Query("from"), r.Query("to")
	today := startDay(time.Now())
	if from == "" && to == "" {
		from = today.AddDate(0, 0, -29).Format(time.DateOnly)
		to = today.Format(time.DateOnly)
	}
	begin, err := time.ParseInLocation(time.DateOnly, from, config.Shanghai)
	end, e := time.ParseInLocation(time.DateOnly, to, config.Shanghai)
	if err != nil || e != nil || end.Before(begin) || end.After(today) || end.Sub(begin) >= 93*24*time.Hour {
		return nil, core.Bad("请选择不超过 93 天的有效日期范围")
	}
	q := filterEmployees(r.DB.Table("ai_usage"), r.Actor, "ai:runtime:cost", "agent_id").Where("created_at>=? AND created_at<?", begin, end.AddDate(0, 0, 1))
	out := []costRow{}
	cols := `to_char(created_at AT TIME ZONE 'Asia/Shanghai','YYYY-MM-DD') AS day,service,model,protocol,count(*) AS calls,
 coalesce(sum(input_tokens),0) AS input,coalesce(sum(output_tokens),0) AS output,
 count(*) FILTER(WHERE state IN ('error','interrupted')) AS failed,count(` + costExpr + `) AS billed,
 round(coalesce(sum(` + costExpr + `),0)/100000000,8)::text AS amount`
	if e := q.Select(cols).Group("day,service,model,protocol").Order("day DESC,service,model,protocol").Limit(20001).Scan(&out).Error; e != nil {
		return nil, e
	}
	if len(out) > 20000 {
		return nil, core.Bad("请缩短成本报表时间范围")
	}
	if e := r.Audit(r.DB, "ai.costs.read", from+" ~ "+to); e != nil {
		return nil, e
	}
	return obj{"from": from, "to": to, "items": out}, store.Fresh(r.DB, r.Actor)
}

type runEvent struct {
	ID           int64     `json:"id"`
	State        string    `json:"state"`
	Phase        string    `json:"phase"`
	ServiceAlias string    `json:"service"`
	Event        string    `json:"event"`
	AtTime       time.Time `json:"at"`
}
type attempt struct {
	ID           int64     `json:"id"`
	State        string    `json:"state"`
	Service      string    `json:"service"`
	Protocol     string    `json:"protocol"`
	Model        string    `json:"model"`
	InputTokens  *int64    `json:"input"`
	OutputTokens *int64    `json:"output"`
	ElapsedMs    int64     `json:"elapsedMs"`
	CreatedAt    time.Time `json:"at"`
	Amount       *string   `json:"amount,omitempty"`
}

func (a *App) runEvents(r *request) (any, error)       { return a.trace(r, false) }
func (a *App) executionEvents(r *request) (any, error) { return a.trace(r, true) }
func (a *App) trace(r *request, admin bool) (any, error) {
	var d AgentRun
	q := r.DB
	if admin {
		q = filterEmployees(q, r.Actor, "ai:runtime:trace", "agent_id")
	} else {
		q = q.Where("user_id=? AND user_revision=? AND flow_run_id IS NULL", r.Actor.ID, r.Actor.Revision)
	}
	if e := q.First(&d, r.ID()).Error; e != nil {
		return nil, e
	}
	if !admin {
		if _, _, e := a.authorizeRun(r.DB, r.Actor, d); e != nil {
			return nil, e
		}
	}
	events := []runEvent{}
	attempts := []attempt{}
	if e := r.DB.Table("ai_run_events").Where("run_id=?", d.ID).Order("id").Find(&events).Error; e != nil {
		return nil, e
	}
	cols := "id,service,protocol,model,state,input_tokens,output_tokens,elapsed_ms,created_at"
	if agentAllowed(r.Actor, d.AgentID, "ai:runtime:cost") {
		cols += ",round(" + costExpr + "/100000000,8)::text AS amount"
	}
	if e := r.DB.Table("ai_usage").Select(cols).Where("run_id=?", d.ID).Order("id").Scan(&attempts).Error; e != nil {
		return nil, e
	}
	if len(events) == 0 {
		events = append(events, runEvent{Event: "snapshot", State: d.State, Phase: d.Phase, AtTime: d.UpdatedAt})
	}
	if e := r.Audit(r.DB, "ai.run.trace", fmt.Sprint(d.ID)); e != nil {
		return nil, e
	}
	return obj{"runId": d.ID, "state": d.State, "agent": d.AgentName, "skill": d.SkillName, "createdAt": d.CreatedAt, "endedAt": d.EndedAt, "events": events, "attempts": attempts}, store.Fresh(r.DB, r.Actor)
}
func (a *App) resolveModel(p modelProfile) (config.ModelService, error) {
	m, ok := a.services().Provider(p.Provider)
	if !ok || !p.Tune.ValidFor(m) || p.Provider == "local" && (p.Selected != "" || p.Tune != (config.Generation{})) {
		return m, core.Bad("所选模型或生成参数不可用")
	}
	if p.Selected != "" {
		if p.Selected != m.Name && !slices.Contains(m.AllowedModels, p.Selected) {
			return m, core.Bad("模型名称不在运维许可清单内")
		}
		m.Name = p.Selected
	}
	m.Tune = p.Tune
	return m, nil
}
