package server

import (
	"context"
	"errors"
	"sync"
	"time"

	"gorm.io/gorm"

	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type serviceHealth struct {
	latest   serviceCheck
	mu       sync.Mutex
	failures int
	until    time.Time
}

func (s *serviceHealth) report(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if agent.Retryable(err) {
		s.failures++
		if s.failures >= 2 {
			s.until = time.Now().Add(30 * time.Second)
		}
	} else if err == nil {
		s.failures = 0
		s.until = time.Time{}
	}
}
func (s *serviceHealth) cooldown() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return max(0, int64(time.Until(s.until).Seconds()))
}
func (a *App) healthFor(alias string) *serviceHealth {
	h, _ := a.modelHealth.LoadOrStore(alias, &serviceHealth{})
	return h.(*serviceHealth)
}

type usageRow struct {
	InputRate, OutputRate *int64
	Model, Protocol       string
	ID                    int64
	RunID                 *int64
	AgentID               int64
	OutputReserved        int64
	Service, Kind, State  string
	CreatedAt             time.Time
}

func (usageRow) TableName() string { return "ai_usage" }

type modelSession struct {
	app       *App
	targets   []modelTarget
	user      core.Actor
	run       AgentRun
	kind      string
	probe     bool
	auxiliary *routeReceipt
}

func (a *App) defaultSession(u core.Actor, kind string) modelSession {
	p := a.services().Model
	return modelSession{app: a, targets: []modelTarget{{"default", p}}, user: u, kind: kind}
}
func (a *App) sessionFor(u core.Actor, run AgentRun, c workerConfig) modelSession {
	targets := c.Services
	if run.Effort != "" {
		targets = append([]modelTarget{}, targets...)
		for i := range targets {
			targets[i].Config.Effort = run.Effort
		}
	}
	return modelSession{app: a, targets: targets, user: u, run: run, kind: run.Kind}
}
func (s modelSession) primary() config.ModelService { return s.targets[0].Config }

func (s modelSession) reserve(ctx context.Context, t modelTarget, switched bool, ceiling int64) (usageRow, error) {
	v := usageRow{Model: t.Config.Name, Protocol: t.Config.Protocol, OutputReserved: ceiling, Service: t.Alias, AgentID: s.run.AgentID, Kind: s.kind, State: "running"}
	if v.Protocol == "" {
		v.Protocol = "openai"
	}
	if s.run.ID > 0 {
		v.RunID = &s.run.ID
	}
	e := s.app.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := reserveGoalCall(tx, s.run); e != nil {
			return e
		}
		// A transaction-scoped lock serializes the daily quota check across workers.
		if t.Config.DailyRequests > 0 || t.Config.DailyOutputTokens > 0 || t.Config.Concurrency > 0 {
			if e := tx.Exec("SELECT pg_advisory_xact_lock(716338114,hashtext(?))", t.Alias).Error; e != nil {
				return e
			}
			// Record the date after acquiring the lock to handle calls waiting at midnight.
			v.CreatedAt = time.Now()
			if cap := t.Config.Concurrency; cap > 0 {
				var n int64
				if e := tx.Model(&usageRow{}).Where("service=? AND state='running'", t.Alias).Count(&n).Error; e != nil {
					return e
				}
				if n >= int64(cap) {
					return core.Fail(429, "内网模型并发已满")
				}
			}
			var used struct{ Calls, Tokens int64 }
			if e := tx.Model(&usageRow{}).Select("count(*) AS calls, coalesce(sum(coalesce(output_tokens,output_reserved)),0) AS tokens").Where("service=? AND created_at >= ?", t.Alias, startDay(v.CreatedAt)).Scan(&used).Error; e != nil {
				return e
			}
			if t.Config.DailyRequests > 0 && used.Calls >= int64(t.Config.DailyRequests) {
				return core.Fail(429, "该服务已达到今日请求限额")
			}
			if cap := t.Config.DailyOutputTokens; cap > 0 && used.Tokens+ceiling > cap {
				return core.Fail(429, "今日输出额度不足，无法预留本次模型响应")
			}
		}
		var price tariff
		if err := tx.Where("service=?", t.Alias).Limit(1).Find(&price).Error; err != nil {
			return err
		}
		if price.Enabled {
			v.InputRate = &price.InputRate
			v.OutputRate = &price.OutputRate
		} else if def := t.Config.Price; def != nil {
			v.InputRate = &def.Input
			v.OutputRate = &def.Output
		}
		if e := store.Fresh(tx, s.user); e != nil {
			return e
		}
		if s.run.ID != 0 {
			if _, _, e := s.app.authorizeRun(tx, s.user, s.run); e != nil {
				return e
			}
			changes := obj{"service_alias": t.Alias, "switched": switched}
			if s.auxiliary != nil {
				changes = obj{"phase": "专用模型正在识别附件"}
			} else if switched {
				changes["phase"] = "主服务繁忙，已切换备用模型"
			}
			res := tx.Model(&AgentRun{}).Where("id=? AND state='running'", s.run.ID).Updates(changes)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return context.Canceled
			}
		}
		return tx.Create(&v).Error
	})
	return v, e
}
func startDay(t time.Time) time.Time {
	year, month, day := t.In(config.Shanghai).Date()
	return time.Date(year, month, day, 0, 0, 0, 0, config.Shanghai)
}
func (s modelSession) call(ctx context.Context, ceiling int64, invoke func(agent.Remote) error) error {
	var last error
	for i, t := range s.targets {
		if e := ctx.Err(); e != nil {
			return e
		}
		health := s.app.healthFor(t.Alias)
		if check, ok := health.snapshot(); !s.probe && ok && check.State == "down" {
			last = core.Fail(503, "内网模型探测未通过，请在运行监控中重新检查")
			if check.Detail == "服务拒绝鉴权，请核对内网服务凭据" {
				return last
			}
			continue
		}
		if !s.probe && health.cooldown() > 0 && i < len(s.targets)-1 {
			continue
		}
		row, err := s.reserve(ctx, t, i > 0, int64(agent.Limit(t.Config, int(ceiling), ceiling == agent.ChatTokens)))
		if err != nil {
			if code, _ := core.Public(err); code == 429 {
				last = err
				continue
			}
			return err
		}
		start := time.Now()
		var usage agent.Usage
		remote := agent.Remote{Service: t.Config, URL: t.Config.Endpoint, Key: t.Config.Key, Model: t.Config.Name, Stream: t.Config.Stream, Observe: func(v agent.Usage) { usage = v }}
		last = invoke(remote)
		if last == nil && s.auxiliary != nil {
			s.auxiliary.Service = t.Alias
		}
		health.report(last)
		state := "ok"
		if last != nil {
			state = "error"
			if errors.Is(last, context.Canceled) {
				state = "cancelled"
			}
		}
		// Record counters even when the upstream or requester disconnected.
		complete, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		err = s.app.DB.WithContext(complete).Model(&row).Updates(obj{"state": state, "input_tokens": usage.Input, "output_tokens": usage.Output, "elapsed_ms": time.Since(start).Milliseconds()}).Error
		stop()
		if err != nil {
			return err
		}
		if !agent.Retryable(last) {
			return last
		}
	}
	if last == nil {
		return core.Fail(503, "可用模型服务未登记")
	}
	return last
}
func (s modelSession) Plan(ctx context.Context, in agent.Input) (plan core.Plan, err error) {
	err = s.call(ctx, agent.PlanTokens, func(r agent.Remote) error {
		var e error
		plan, e = r.Plan(ctx, in)
		return e
	})
	return
}
func (s modelSession) extract(ctx context.Context, q string, hits []agent.Hit) (out []agent.Quote, err error) {
	err = s.call(ctx, agent.ExtractTokens, func(r agent.Remote) error {
		var e error
		out, e = r.Extract(ctx, q, hits)
		return e
	})
	return
}
func (s modelSession) Chat(ctx context.Context, in agent.ChatInput) (out agent.ChatOutput, err error) {
	err = s.call(ctx, agent.ChatTokens, func(r agent.Remote) error {
		var e error
		out, e = r.Chat(ctx, in)
		return e
	})
	return
}
