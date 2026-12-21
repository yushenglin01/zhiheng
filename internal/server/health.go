package server

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"zhiheng/internal/agent"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type serviceCheck struct {
	ID        int64     `json:"id"`
	Kind      string    `json:"kind"`
	Service   string    `json:"service"`
	State     string    `json:"state"`
	Detail    string    `json:"detail"`
	Cause     string    `json:"cause"`
	ElapsedMS int64     `json:"elapsedMs"`
	CheckedAt time.Time `json:"checkedAt"`
	Cooldown  int64     `json:"cooldown" gorm:"-"`
}

func (serviceCheck) TableName() string { return "ai_service_checks" }
func (s *serviceHealth) snapshot() (serviceCheck, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.latest
	v.Cooldown = max(0, int64(time.Until(s.until).Seconds()))
	if v.Service == "" {
		return v, false
	}
	if v.Cooldown == 0 && v.State == "cooldown" {
		v.State = "unknown"
		v.Detail = "冷却结束，请重新检查"
	}
	if v.Cooldown > 0 && v.State != "down" {
		v.State = "cooldown"
		v.Detail = "服务暂时繁忙，优先使用已授权的备用服务"
	}
	if time.Since(v.CheckedAt) > 15*time.Minute {
		v.State = "unknown"
		v.Detail = "探测结果已过期，请重新检查"
	}
	return v, true
}
func (s *serviceHealth) observed(v serviceCheck) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.CheckedAt.Before(s.latest.CheckedAt) {
		return
	}
	s.latest = v
	if v.State == "cooldown" {
		s.until = time.Now().Add(30 * time.Second)
	}
	if v.State == "ok" {
		s.failures = 0
		s.until = time.Time{}
	}
}
func (a *App) requestProbes() {
	select {
	case a.probeQueue <- struct{}{}:
	default:
	}
}
func (a *App) healthLoop(ctx context.Context) {
	if len(a.providers()) <= 1 {
		return
	}
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	cause := "startup"
	for ctx.Err() == nil {
		_ = a.probeServices(ctx, core.Actor{}, cause, false)
		select {
		case <-ctx.Done():
			return
		case <-a.probeQueue:
			cause = "configuration"
		case <-tick.C:
			cause = "periodic"
		}
	}
}
func (a *App) probeServices(ctx context.Context, u core.Actor, cause string, tools bool) error {
	if !a.checkLock.TryLock() {
		return core.Fail(409, "检查正在进行，请稍后刷新")
	}
	defer a.checkLock.Unlock()
	type job struct {
		kind, name string
		tool       *toolBinding
	}
	list := []job{}
	for _, p := range a.providers() {
		if p.Alias != "local" {
			list = append(list, job{"model", p.Alias, nil})
		}
	}
	if tools {
		var bindings []toolBinding
		if err := a.DB.WithContext(ctx).Where("active").Order("id").Find(&bindings).Error; err != nil {
			return err
		}
		for i, v := range bindings {
			svc := a.services().MCP[v.Service]
			if svc.Extension != nil && !svc.Extension.Allows(u) {
				continue
			}
			list = append(list, job{"tool", v.Code, &bindings[i]})
		}
	}
	var group sync.WaitGroup
	q := make(chan job)
	errs := make(chan error, len(list))
	for i := 0; i < min(4, len(list)); i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			for task := range q {
				start := time.Now()
				once, stop := context.WithTimeout(ctx, 6*time.Second)
				var res agent.Probe
				if task.tool == nil {
					p, _ := a.services().Provider(task.name)
					res = agent.ProbeModel(once, p)
				} else {
					v := *task.tool
					c := a.services().MCP[v.Service]
					res = agent.Probe{State: "down", Detail: "服务或工具未登记，请核对授权清单"}
					if a.knownTool(v) && store.Fresh(a.DB.WithContext(once), u) == nil {
						_, err := (agent.PrivateTools{Service: c}).Invoke(once, agent.ToolRequest{User: u, Name: v.Remote, CheckOnly: true})
						if err == nil {
							res = agent.Probe{State: "ok", Detail: "工具声明、参数和只读权限校验通过"}
						} else {
							res = agent.Probe{State: "down", Detail: "工具握手失败，请核对只读声明、参数和权限"}
							if c.Endpoint != "" && c.Extension == nil {
								if x := agent.ProbeMCPTransport(once, c); x.State == "down" || x.State == "cooldown" {
									res = x
								}
							}
						}
					}
				}
				stop()
				row := serviceCheck{Kind: task.kind, Service: task.name, State: res.State, Detail: res.Detail, Cause: cause, ElapsedMS: time.Since(start).Milliseconds(), CheckedAt: time.Now()}
				if err := a.DB.WithContext(ctx).Create(&row).Error; err != nil {
					errs <- err
					continue
				}
				if row.Kind == "model" {
					a.healthFor(row.Service).observed(row)
				}
			}
		}()
	}
	for _, task := range list {
		if ctx.Err() != nil {
			break
		}
		q <- task
	}
	close(q)
	group.Wait()
	close(errs)
	for err := range errs {
		return err
	}
	return ctx.Err()
}
func (a *App) diagnostics(r *request) (any, error) {
	u := r.Actor
	if !u.Can("ai:model:view") || !u.Can("ai:tool:view") {
		return nil, core.Denied
	}
	if r.Request.Method == http.MethodPost {
		if !u.Can("ai:model:test") || !u.Can("ai:tool:test") {
			return nil, core.Denied
		}
		if !a.limiter.Take("diagnostics:"+u.Login, 5, time.Minute) {
			return nil, core.Fail(429, "检查过于频繁")
		}
		if err := r.Audit(r.DB, "ai.diagnose", "检查已登记服务"); err != nil {
			return nil, err
		}
		if err := a.probeServices(r.Ctx(), u, "manual", true); err != nil {
			return nil, err
		}
	}
	items := []serviceCheck{}
	names := []string{}
	if _, ok := a.services().Provider("default"); !ok {
		items = append(items, serviceCheck{Kind: "model", Service: "default", State: "missing", Detail: "未配置默认模型。可继续使用本地规则，需对话时请由运维登记服务。"})
	}
	for _, p := range a.providers() {
		if p.Alias == "local" {
			continue
		}
		names = append(names, p.Alias)
		v, ok := a.healthFor(p.Alias).snapshot()
		if !ok {
			v = serviceCheck{Kind: "model", Service: p.Alias, State: "unknown", Detail: "等待首次检查"}
		}
		items = append(items, v)
	}
	var tools []toolBinding
	if err := r.DB.Where("active").Order("id").Find(&tools).Error; err != nil {
		return nil, err
	}
	codes := []string{}
	for _, v := range tools {
		if ext := a.services().MCP[v.Service].Extension; ext != nil && !ext.Allows(u) {
			continue
		}
		codes = append(codes, v.Code)
	}
	var last []serviceCheck
	if len(codes) > 0 {
		if err := r.DB.Select("DISTINCT ON(service) *").Where("kind='tool' AND service IN ?", codes).Order("service,id DESC").Find(&last).Error; err != nil {
			return nil, err
		}
	}
	for _, code := range codes {
		i := slices.IndexFunc(last, func(v serviceCheck) bool { return v.Service == code })
		if i >= 0 {
			items = append(items, last[i])
		} else {
			items = append(items, serviceCheck{Kind: "tool", Service: code, State: "unknown", Detail: "请运行检查，验证工具声明"})
		}
	}
	if len(codes) == 0 {
		items = append(items, serviceCheck{Kind: "tool", Service: "MCP", State: "missing", Detail: "没有已启用的工具，按需在工具管理中绑定内网服务"})
	}
	history := []serviceCheck{}
	if err := r.DB.Where("(kind='tool' AND service IN ?) OR (kind='model' AND service IN ?)", codes, names).Order("id DESC").Limit(80).Find(&history).Error; err != nil {
		return nil, err
	}
	return obj{"items": items, "history": history}, store.Fresh(r.DB, u)
}
