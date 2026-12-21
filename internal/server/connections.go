package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/data"
	"zhiheng/internal/store"
)

func (a *App) registered(c store.PGConnection) bool {
	target, ok := a.Cfg.Services.Targets[c.Target]
	return ok && c.Endpoint == core.JSON(target)
}

func (a *App) readSnapshot(ctx context.Context, in data.Input) (data.Snapshot, error) {
	if in.Kind == "csv" || !strings.HasPrefix(in.Alias, "@") {
		return in.Read(ctx, a.Cfg.Services)
	}
	var conn store.PGConnection
	if err := a.DB.WithContext(ctx).Where("alias=? AND active", in.Alias).First(&conn).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return data.Snapshot{}, core.Bad("只读连接已停用或不存在")
		}
		return data.Snapshot{}, err
	}
	cfg, err := data.ResolveConnection(a.Cfg, conn)
	if err != nil {
		return data.Snapshot{}, err
	}
	snap, e := in.Read(ctx, config.Services{Sources: map[string]config.Connection{in.Alias: cfg}})
	if e != nil {
		return data.Snapshot{}, e
	}
	var count int64
	if e = a.DB.WithContext(ctx).Model(&store.PGConnection{}).Where("id=? AND active AND revision=?", conn.ID, conn.Revision).Count(&count).Error; e != nil {
		return data.Snapshot{}, e
	}
	if count != 1 {
		return data.Snapshot{}, core.Conflict
	}
	return snap, nil
}

func (a *App) connections(r *request) (any, error) {
	var list []store.PGConnection
	if e := r.DB.Omit("Secret").Order("id DESC").Find(&list).Error; e != nil {
		return nil, e
	}
	type view struct {
		store.PGConnection
		Registered bool `json:"registered"`
	}
	rows := make([]view, 0, len(list))
	for _, item := range list {
		rows = append(rows, view{item, a.registered(item)})
	}
	return obj{"items": rows, "targets": a.Cfg.Services.Targets}, nil
}

func (a *App) createConnection(r *request) (any, error) {
	if !a.limiter.Take("pg:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Fail(429, "请稍后再测试连接")
	}
	var in struct {
		Name     string `json:"name"`
		Target   string `json:"target"`
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if e := r.BindJSON(&in); e != nil {
		return nil, e
	}
	target, ok := a.Cfg.Services.Targets[in.Target]
	if !ok || !core.Text(in.Name, 60) || !core.Text(in.Login, 63) || len(in.Login) > 63 || strings.ContainsAny(in.Login, ":/@?&#% ,\\") {
		return nil, core.Bad("请检查连接名称、授权目标和只读账号")
	}
	c := store.PGConnection{Alias: "@" + config.Random(8), Name: in.Name, Target: in.Target, Endpoint: core.JSON(target), Login: in.Login, Active: true, Revision: 1, CreatedBy: r.Actor.ID}
	if e := data.ProtectPassword(a.Cfg.Key, &c, in.Password); e != nil {
		return nil, e
	}
	if err := a.checkConnection(r, c); err != nil {
		return nil, err
	}
	err := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		if e := tx.Create(&c).Error; e != nil {
			return e
		}
		return r.Audit(tx, "connection.create", c.Name)
	})
	return c, err
}

func (a *App) checkConnection(r *request, c store.PGConnection) error {
	resolved, err := data.ResolveConnection(a.Cfg, c)
	if err == nil {
		err = data.CheckConnection(r.Ctx(), resolved)
	}
	if err != nil {
		_ = store.Audit(r.DB, r.Actor, "connection.check", c.Target, "failed", r.RID)
	}
	return err
}

func (a *App) updateConnection(r *request) (any, error) {
	if !a.limiter.Take("pg:"+r.Actor.Login, 20, time.Minute) {
		return nil, core.Fail(429, "请稍后再测试连接")
	}
	var in struct {
		Revision int64  `json:"revision"`
		Active   *bool  `json:"active"`
		Password string `json:"password"`
	}
	if err := r.BindJSON(&in); err != nil {
		return nil, err
	}
	if in.Active == nil || !*in.Active && in.Password != "" {
		return nil, core.Bad("请单独停用连接或更新密码")
	}
	var c store.PGConnection
	if e := r.DB.First(&c, r.ID()).Error; e != nil {
		return nil, e
	}
	if c.Revision != in.Revision {
		return nil, core.Conflict
	}
	c.Active = *in.Active
	action := "connection.disable"
	if c.Active {
		action = "connection.enable"
		if in.Password != "" {
			if e := data.ProtectPassword(a.Cfg.Key, &c, in.Password); e != nil {
				return nil, e
			}
			action = "connection.rotate"
		}
		if e := a.checkConnection(r, c); e != nil {
			return nil, e
		}
	}
	c.Revision++
	e := r.DB.Transaction(func(tx *gorm.DB) error {
		if e := store.Fresh(tx, r.Actor); e != nil {
			return e
		}
		result := tx.Model(&store.PGConnection{}).Where("id=? AND revision=?", c.ID, in.Revision).Updates(map[string]any{"secret": c.Secret, "active": c.Active, "revision": c.Revision})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return core.Conflict
		}
		return r.Audit(tx, action, c.Name)
	})
	return obj{"ok": true}, e
}
