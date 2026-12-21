package server

import (
	"fmt"
	"time"

	"gorm.io/gorm"
	"zhiheng/internal/auth"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// A production database receives its marker only when its first local admin
// is created. An existing account reset or a restored install cannot claim it.
func (a *App) setupOwner(u core.Actor) bool {
	return !a.Cfg.Demo && a.spaceID == 0 && u.SpaceID == 0 && u.Admin() && !u.SSO && u.Login == "admin"
}
func (a *App) setupPhase(db *gorm.DB, u core.Actor) (string, error) {
	if !a.setupOwner(u) {
		return "", nil
	}
	key, phase := "setup.guide", "guide"
	if u.MustChange {
		if u.Revision != 1 {
			return "", nil
		}
		key, phase = "setup.pending", "initialize"
	}
	var n int64
	if e := db.Model(&store.Setting{}).Where("key=? AND value=?", key, fmt.Sprint(u.ID)).Count(&n).Error; e != nil {
		return "", e
	}
	if n != 1 {
		return "", nil
	}
	return phase, nil
}
func (a *App) initialize(r *request) (any, error) {
	if r.Token != nil || !a.setupOwner(r.Actor) || !r.Actor.MustChange || r.Actor.Revision != 1 {
		return nil, core.Denied
	}
	var p struct {
		Title string `json:"title"`
		Name  string `json:"name"`
		Old   string `json:"old"`
		New   string `json:"new"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !core.Text(p.Title, 12) || !core.Text(p.Name, 48) {
		return nil, core.Bad("请核对站点名称和管理员姓名")
	}
	if !a.limiter.Take("pw:"+r.Actor.Login, 6, 15*time.Minute) {
		return nil, core.Fail(429, "操作过于频繁")
	}
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		// A force-change session cannot use request.manage (which calls Fresh).
		if e := tx.Exec("SELECT pg_advisory_xact_lock(716338111)").Error; e != nil {
			return e
		}
		phase, e := a.setupPhase(tx, r.Actor)
		if e != nil {
			return e
		}
		if phase != "initialize" {
			return core.Denied
		}
		if e = auth.Change(tx, r.Actor, p.Old, p.New, r.RID); e != nil {
			return e
		}
		if e = tx.Model(&store.User{}).Where("id=?", r.Actor.ID).Update("name", p.Name).Error; e != nil {
			return e
		}
		if e = tx.Create(&[]store.Setting{
			{Key: "site.options", Value: core.JSON(siteOptions{Title: p.Title, Revision: 1})},
			{Key: "setup.guide", Value: fmt.Sprint(r.Actor.ID)},
		}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "setup.initialize", "首次初始化")
	})
	if err == nil {
		a.cookie(r, "", -1)
	}
	return obj{"ok": true}, err
}

func (a *App) finishSetup(r *request) (any, error) {
	if r.Token != nil || !a.setupOwner(r.Actor) {
		return nil, core.Denied
	}
	err := r.manage(func(tx *gorm.DB) error {
		res := tx.Where("key='setup.guide' AND value=?", fmt.Sprint(r.Actor.ID)).Delete(&store.Setting{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, "setup.finish", "关闭首次配置提醒")
	})
	return obj{"ok": true}, err
}

func (a *App) setupStatus(r *request) (any, error) {
	if r.Token != nil || !r.Actor.Admin() || r.Actor.SSO || a.spaceID != 0 {
		return nil, core.Denied
	}
	var published, profiles int64
	if e := r.DB.Model(&store.Source{}).Where("current_id>0").Count(&published).Error; e != nil {
		return nil, e
	}
	reachable := []string{}
	enabled := 0
	for _, p := range a.providers() {
		if p.Alias == "local" {
			continue
		}
		enabled++
		if v, ok := a.healthFor(p.Alias).snapshot(); ok && (v.State == "ok" || v.State == "reachable") {
			reachable = append(reachable, p.Alias)
		}
	}
	if len(reachable) > 0 {
		if e := r.DB.Model(&modelProfile{}).Where("active AND provider IN ?", reachable).Count(&profiles).Error; e != nil {
			return nil, e
		}
	}
	registered := len(a.Cfg.Services.Models)
	if _, ok := a.Cfg.Services.Provider("default"); ok {
		registered++
	}
	return obj{"ready": a.ready.Load(), "published": published, "registered": registered, "enabled": enabled, "reachable": len(reachable), "profiles": profiles}, store.Fresh(r.DB, r.Actor)
}
func (a *App) setupProbe(r *request) (any, error) {
	if r.Token != nil || !r.Actor.Admin() || r.Actor.SSO || a.spaceID != 0 || !r.Actor.Can("ai:model:view") {
		return nil, core.Denied
	}
	var p struct {
		Confirm bool `json:"confirm"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !p.Confirm {
		return nil, core.Bad("请确认检查已启用的模型服务")
	}
	if !a.limiter.Take("diagnostics:"+r.Actor.Login, 5, time.Minute) {
		return nil, core.Fail(429, "检查过于频繁")
	}
	if e := store.Fresh(r.DB, r.Actor); e != nil {
		return nil, e
	}
	if err := r.Audit(r.DB, "setup.probe", "检查内网模型"); err != nil {
		return nil, err
	}
	if e := a.probeServices(r.Ctx(), r.Actor, "manual", false); e != nil {
		return nil, e
	}
	return a.setupStatus(r)
}
