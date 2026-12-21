package server

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/extensions"
	"zhiheng/internal/store"
	"zhiheng/sdk/plugin"
)

const modelServicesCode = "ai:model:connections"
const toolServicesCode = "ai:tool:connections"
const credentialCode = "ai:skill:credential"

func (a *App) connectionRoutes(g *gin.RouterGroup) {
	const either = modelServicesCode + "|" + toolServicesCode
	g.GET("/services", a.wrap(either, a.serviceDirectory))
	g.POST("/services/check", a.wrap(either, a.checkService))
	g.PUT("/services", a.wrap(either, a.configureService))
	g.GET("/skills/:id/credential", a.wrap(credentialCode, a.skillCredentialState))
	g.PUT("/skills/:id/credential", a.wrap(credentialCode, a.setSkillCredential))
	g.DELETE("/skills/:id/credential", a.wrap(credentialCode, a.setSkillCredential))
}
func maySetService(r *request, base config.Services, v serviceChoice) bool {
	if r.Token != nil {
		return false
	}
	switch v.Kind {
	case "model", "embedding":
		return r.Actor.Can(modelServicesCode)
	case "mcp":
		return r.Actor.Can(toolServicesCode)
	case "extension":
		x, ok := base.Extensions[v.Alias]
		return ok && x.Allows(r.Actor) && r.Actor.Can(toolServicesCode)
	}
	return false
}
func (a *App) serviceDirectory(r *request) (any, error) {
	s := a.registry.Load()
	if s == nil || !a.running.Load() {
		return nil, core.Fail(503, "当前工作空间尚未就绪")
	}
	base := a.Cfg.Services
	items := []obj{}
	for _, key := range slices.Sorted(maps.Keys(s.selected)) {
		v := s.selected[key].Choice
		if !maySetService(r, base, v) {
			continue
		}
		row := obj{"choice": v, "invalid": s.invalid[key]}
		switch v.Kind {
		case "model":
			p, _ := base.Provider(v.Alias)
			names := []string{p.Name}
			for _, k := range p.AllowedModels {
				if !slices.Contains(names, k) {
					names = append(names, k)
				}
			}
			row["models"], row["cap"], row["streamable"], row["protocol"] = names, p.Concurrency, p.Stream, p.Protocol
		case "mcp":
			m := base.MCP[v.Alias]
			row["tools"], row["timeout"], row["protocol"] = slices.Sorted(maps.Keys(m.Tools)), m.Timeout, m.Transport
		case "extension":
			versions := []obj{}
			for _, ext := range registryVersions(base, v.Alias) {
				versions = append(versions, obj{"info": extInfo(&ext), "timeout": ext.Timeout, "digest": ext.Digest})
			}
			row["versions"], row["protocol"] = versions, base.Extensions[v.Alias].Protocol
		case "embedding":
			row["protocol"] = "embeddings"
		}
		items = append(items, row)
	}
	type change struct {
		Alias     string    `json:"alias"`
		Kind      string    `json:"kind"`
		Active    bool      `json:"active"`
		Version   string    `json:"version"`
		Revision  int64     `json:"revision"`
		CreatedAt time.Time `json:"createdAt"`
	}
	var changes []change
	if e := r.DB.Table("ai_service_changes").Order("id DESC").Limit(100).Find(&changes).Error; e != nil {
		return nil, e
	}
	history := []change{}
	for _, x := range changes {
		if stored, ok := s.selected[registryKey(x.Kind, x.Alias)]; ok && maySetService(r, base, stored.Choice) {
			history = append(history, x)
		}
	}
	return obj{"revision": s.revision, "items": items, "history": history}, nil
}

type serviceSubmit struct {
	Revision int64         `json:"revision"`
	Choice   serviceChoice `json:"choice"`
}

func (a *App) parseService(r *request) (serviceSubmit, error) {
	var p serviceSubmit
	if e := r.BindJSON(&p); e != nil {
		return p, e
	}
	s := a.registry.Load()
	if !a.running.Load() || s == nil || !maySetService(r, a.Cfg.Services, p.Choice) {
		return p, core.Denied
	}
	if p.Revision != s.revision {
		return p, core.Conflict
	}
	if _, ok := s.selected[p.Choice.id()]; !ok {
		return p, core.Bad("选择的服务不在本空间许可清单中")
	}
	_, _, _, e := effectiveChoice(a.Cfg.Services, p.Choice)
	return p, e
}

func (a *App) probeChoice(r *request, v serviceChoice) (obj, error) {
	ctx, cancel := context.WithTimeout(r.Ctx(), 42*time.Second)
	defer cancel()
	if !a.limiter.Take("service-setup:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Fail(429, "服务校验过于频繁")
	}
	base := a.Cfg.Services
	m, t, x, e := effectiveChoice(base, v)
	if e != nil {
		return nil, e
	}
	start := time.Now()
	msg := ""
	switch v.Kind {
	case "embedding":
		_, e = agent.Rerank(ctx, base.Embeddings[v.Alias], "测试", []agent.Hit{{Content: "内网向量测试"}})
		msg = "向量格式、维度和数量校验通过"
	case "model":
		p := agent.ProbeModel(ctx, m)
		if p.State != "reachable" {
			e = core.Fail(502, p.Detail)
		}
		msg = p.Detail
	case "extension":
		if !x.Allows(r.Actor) {
			return nil, core.Denied
		}
		_, e = extensions.Run(ctx, x, plugin.Request{}, true, nil)
		msg = "受控进程启动、摘要与协议握手通过"
		if e == nil && x.Protocol == "acp" && len(base.RuntimeVersions[v.Alias]) > 0 {
			x.ReadFiles = false
			x.WriteFiles = false
			out, err := extensions.Run(ctx, x, plugin.Request{Input: "系统连通性验证。请仅回复大写 OK"}, false, nil)
			if err != nil || out.Text != "OK" || len(out.Files) > 0 {
				return nil, core.Fail(502, "运行时验证未通过，当前版本不变")
			}
			msg = "启动、摘要、握手与隔离会话回复验证通过"
		}
	case "mcp":
		mcp := agent.PrivateTools{Service: t}
		for _, name := range v.Tools {
			if _, e = mcp.Invoke(ctx, agent.ToolRequest{User: r.Actor, Name: name, CheckOnly: true}); e != nil {
				break
			}
		}
		msg = fmt.Sprintf("已刷新并核对 %d 个只读工具和参数", len(v.Tools))
	}
	if err := r.Audit(r.DB, "ai.service.check", fmt.Sprintf("%s · 成功=%t", v.id(), e == nil)); err != nil {
		return nil, err
	}
	if e != nil {
		return nil, e
	}
	return obj{"ok": true, "detail": msg, "elapsedMs": time.Since(start).Milliseconds(), "tools": v.Tools}, store.Fresh(r.DB, r.Actor)
}
func (a *App) checkService(r *request) (any, error) {
	p, e := a.parseService(r)
	if e != nil {
		return nil, e
	}
	return a.probeChoice(r, p.Choice)
}
func (a *App) configureService(r *request) (any, error) {
	p, e := a.parseService(r)
	if e != nil {
		return nil, e
	}
	v := p.Choice
	base := a.Cfg.Services
	if v.Active && v.Kind != "model" {
		if _, e = a.probeChoice(r, v); e != nil {
			return nil, e
		}
	}
	a.registryWrite.Lock()
	defer a.registryWrite.Unlock()
	var next *connectionSnapshot
	e = r.manage(func(tx *gorm.DB) error {
		rev, stored, err := a.readRegistry(tx)
		if err != nil {
			return err
		}
		if !a.running.Load() || rev != p.Revision {
			return core.Conflict
		}
		if v.Kind == "embedding" && v.Active {
			for k, c := range stored {
				if c.Choice.Kind == "embedding" && c.Choice.Active {
					c.Choice.Active = false
					stored[k] = c
				}
			}
		}
		stored[v.id()] = serviceSetting{Choice: v, Fingerprint: serviceStamp(base, v)}
		next, err = buildSnapshot(base, rev+1, stored)
		if err != nil {
			return err
		}
		if next.invalid[v.id()] {
			return core.Conflict
		}
		res := tx.Exec("UPDATE ai_service_registry SET revision=revision+1,settings=?::jsonb,updated_at=now() WHERE id=1 AND revision=?", core.JSON(stored), rev)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		if err = tx.Exec("INSERT INTO ai_service_changes(kind,alias,version,active,revision,actor_id) VALUES (?,?,?,?,?,?)", v.Kind, v.Alias, v.Version, v.Active, rev+1, r.Actor.ID).Error; err != nil {
			return err
		}
		return r.Audit(tx, "ai.service.configure", fmt.Sprintf("%s · 版本 %s · 启用=%t · 修订 %d", v.id(), v.Version, v.Active, rev+1))
	})
	if e != nil {
		return nil, e
	}
	a.registry.Store(next)
	if v.Kind == "model" {
		a.modelHealth.Delete(v.Alias)
	}
	a.requestProbes()
	return obj{"revision": next.revision}, nil
}

type credentialLink struct {
	SkillID  int64 `gorm:"primaryKey"`
	Service  string
	Remote   string
	Slot     string
	Revision int64
}

func (credentialLink) TableName() string { return "ai_skill_credentials" }
func (a *App) bindSecret(tx *gorm.DB, c *workerConfig) error {
	var refs []credentialLink
	if e := tx.Where("skill_id=?", c.Skill.ID).Limit(1).Find(&refs).Error; e != nil {
		return e
	}
	if len(refs) == 0 {
		return nil
	}
	ref := refs[0]
	key := a.Cfg.Services.ToolCredentials[ref.Service][ref.Slot]
	if key == "" || ref.Service != c.Tool.Service || ref.Remote != c.Tool.Remote || c.MCP.Extension != nil {
		return core.Fail(409, "技能凭据已失效，请重新登记")
	}
	c.MCP.Key = key
	c.MCP.CredentialVersion = ref.Revision
	return nil
}
func credentialSource(db *gorm.DB, id int64) (skill, toolBinding, error) {
	var s skill
	var t toolBinding
	if e := db.First(&s, id).Error; e != nil {
		return s, t, e
	}
	if s.ToolID == nil || s.Kind != "tool" {
		return s, t, core.Bad("请选择工具技能")
	}
	e := db.First(&t, *s.ToolID).Error
	return s, t, e
}
func (a *App) skillCredentialState(r *request) (any, error) {
	if r.Token != nil {
		return nil, core.Denied
	}
	s, t, e := credentialSource(r.DB, r.ID())
	if e != nil {
		return nil, e
	}
	var refs []credentialLink
	if e = r.DB.Where("skill_id=?", s.ID).Find(&refs).Error; e != nil {
		return nil, e
	}
	row := obj{"slots": slices.Sorted(maps.Keys(a.Cfg.Services.ToolCredentials[t.Service])), "revision": s.Revision, "service": t.Service, "remote": t.Remote}
	if len(refs) > 0 {
		row["slot"] = refs[0].Slot
	}
	return row, nil
}
func (a *App) setSkillCredential(r *request) (any, error) {
	var in struct {
		Revision int64  `json:"revision"`
		Slot     string `json:"slot"`
	}
	if r.Token != nil {
		return nil, core.Denied
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		s, t, e := credentialSource(tx, r.ID())
		if e != nil {
			return e
		}
		if s.Revision != in.Revision {
			return core.Conflict
		}
		remove := r.Request.Method == "DELETE"
		if !remove {
			if e = skillEditable(tx, s.ID); e != nil {
				return e
			}
		}
		if !remove && (!a.knownTool(t) || a.Cfg.Services.ToolCredentials[t.Service][in.Slot] == "") {
			return core.Bad("请选择本服务已登记的凭据代号")
		}
		if remove {
			res := tx.Where("skill_id=?", s.ID).Delete(&credentialLink{})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return core.Missing
			}
		} else if e := tx.Exec("INSERT INTO ai_skill_credentials(skill_id,service,remote,slot,revision) VALUES (?,?,?,?,?) ON CONFLICT (skill_id) DO UPDATE SET service=excluded.service,remote=excluded.remote,slot=excluded.slot,revision=excluded.revision,updated_at=now()", s.ID, t.Service, t.Remote, in.Slot, s.Revision+1).Error; e != nil {
			return e
		}
		if e := tx.Exec("UPDATE ai_skills SET revision=revision+1 WHERE id=?", s.ID).Error; e != nil {
			return e
		}
		return r.Audit(tx, "ai.skill.credential", fmt.Sprintf("技能 #%d · 移除专用凭据=%t", s.ID, remove))
	})
}
