package server

import (
	"context"
	"fmt"
	"path"
	"sort"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/agent"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/localindex"
	"zhiheng/internal/store"
)

type folderSync struct {
	Alias         string     `json:"alias" gorm:"primaryKey"`
	OwnerID       int64      `json:"ownerId"`
	OwnerRevision int64      `json:"-"`
	Revision      int64      `json:"revision"`
	Stamp         string     `json:"-"`
	Enabled       bool       `json:"enabled"`
	Minutes       int        `json:"minutes"`
	NextAt        time.Time  `json:"nextAt"`
	CheckedAt     *time.Time `json:"checkedAt"`
	Issue         string     `json:"issue"`
}

func (folderSync) TableName() string { return "knowledge_mounts" }

type folderFile struct {
	ID         int64     `json:"id"`
	Alias      string    `json:"alias"`
	Path       string    `json:"path"`
	Digest     string    `json:"-"`
	DocumentID *int64    `json:"documentId,omitempty"`
	State      string    `json:"state"`
	Attempts   int       `json:"attempts"`
	Issue      string    `json:"issue"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

func (folderFile) TableName() string { return "knowledge_mount_files" }
func (a *App) maySync(user core.Actor, alias string) bool {
	f, ok := a.Cfg.Services.LibraryFolders[alias]
	if !ok || f.SpaceID != a.spaceID || !user.Can("ai:library:sync") || !user.Admin() && user.Dept != f.Department {
		return false
	}
	for _, act := range []string{"knowledge:document:create", "knowledge:document:update", "knowledge:document:delete", "knowledge:document:search"} {
		if !user.DocumentVisible(0, user.ID, f.Department, f.Level, act) {
			return false
		}
	}
	return true
}
func (a *App) folders(r *request) (any, error) {
	type entry struct {
		folderSync
		config.LibraryFolder
		Files []folderFile `json:"files"`
	}
	out := []entry{}
	for alias, cfg := range a.Cfg.Services.LibraryFolders {
		if !a.maySync(r.Actor, alias) {
			continue
		}
		var m folderSync
		if e := r.DB.Where("alias=?", alias).Limit(1).Find(&m).Error; e != nil {
			return nil, e
		}
		if m.Alias == "" {
			m = folderSync{Alias: alias, Minutes: 30}
		}
		item := entry{folderSync: m, LibraryFolder: cfg, Files: []folderFile{}}
		if m.OwnerID != 0 && !r.Actor.Admin() && m.OwnerID != r.Actor.ID {
			continue
		}
		if e := r.DB.Where("alias=?", alias).Order("updated_at DESC,id DESC").Limit(500).Find(&item.Files).Error; e != nil {
			return nil, e
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	return out, nil
}
func (a *App) folderChange(r *request) (any, error) {
	var p struct {
		Revision int64  `json:"revision"`
		Minutes  int    `json:"minutes"`
		Action   string `json:"action"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	alias := r.Param("alias")
	if !a.maySync(r.Actor, alias) {
		return nil, core.Denied
	}
	if !a.limiter.Take("folders:"+r.Actor.Login, 30, time.Minute) {
		return nil, core.Fail(429, "目录扫描过于频繁")
	}
	if p.Action != "enable" && p.Action != "pause" && p.Action != "scan" && p.Action != "retry" && p.Action != "rebuild" {
		return nil, core.Bad("请输入有效的目录操作")
	}
	cfg := a.Cfg.Services.LibraryFolders[alias]
	var m folderSync
	e := r.manage(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("alias=?", alias).Limit(1).Find(&m).Error; e != nil {
			return e
		}
		if m.Revision != p.Revision {
			return core.Conflict
		}
		if m.OwnerID != 0 && m.OwnerID != r.Actor.ID && !r.Actor.Admin() {
			return core.Denied
		}
		switch p.Action {
		case "enable":
			if p.Minutes < 5 || p.Minutes > 1440 {
				return core.Bad("扫描间隔为 5 到 1440 分钟")
			}
			m.Alias = alias
			m.Stamp = tokenHash(core.JSON(cfg))
			m.OwnerID = r.Actor.ID
			m.OwnerRevision = r.Actor.Revision
			m.Enabled = true
			m.Minutes = p.Minutes
		case "pause":
			if m.Alias == "" {
				return core.Conflict
			}
			m.Enabled = false
			if e := hideMount(tx, alias); e != nil {
				return e
			}
		default:
			if !m.Enabled || m.Stamp != tokenHash(core.JSON(cfg)) {
				return core.Conflict
			}
		}
		m.Revision++
		m.NextAt = time.Now().Add(time.Duration(m.Minutes) * time.Minute)
		m.Issue = ""
		if e := tx.Save(&m).Error; e != nil {
			return e
		}
		return r.Audit(tx, "knowledge.folder."+p.Action, alias)
	})
	if e != nil {
		return nil, e
	}
	if m.Enabled {
		if e := a.scanMount(r.Ctx(), m, p.Action); e != nil {
			return nil, e
		}
		if e := r.DB.Where("alias=?", alias).First(&m).Error; e != nil {
			return nil, e
		}
	}
	return m, nil
}
func hideMount(tx *gorm.DB, alias string) error {
	ids := tx.Model(&folderFile{}).Select("document_id").Where("alias=? AND document_id IS NOT NULL", alias)
	if e := tx.Model(&store.Document{}).Where("managed AND NOT retired AND id IN (?)", ids).Updates(obj{"retired": true, "revision": gorm.Expr("revision+1")}).Error; e != nil {
		return e
	}
	if e := tx.Where("document_id IN (?)", ids).Delete(&indexedChunk{}).Error; e != nil {
		return e
	}
	return tx.Model(&folderFile{}).Where("alias=? AND state='synced'", alias).Update("state", "withdrawn").Error
}
func (a *App) scanMount(ctx context.Context, expected folderSync, op string) error {
	tx := a.DB.WithContext(ctx)
	alias := expected.Alias
	cfg := a.Cfg.Services.LibraryFolders[alias]
	user, e := flowUser(tx, expected.OwnerID, expected.OwnerRevision)
	if e != nil && !businessFailure(e) {
		return e
	}
	valid := e == nil && a.maySync(user, alias) && expected.Stamp == tokenHash(core.JSON(cfg))
	var inputs map[string]localindex.Input
	var issue error
	if valid {
		inputs, issue = localindex.ReadFolder(localindex.LibraryRoot, alias)
	}
	return tx.Transaction(func(tx *gorm.DB) error {
		var m folderSync
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("alias=?", alias).First(&m).Error; e != nil {
			return e
		}
		if !m.Enabled || m.Revision != expected.Revision {
			return core.Conflict
		}
		now := time.Now()
		m.CheckedAt = &now
		m.NextAt = now.Add(time.Duration(m.Minutes) * time.Minute)
		m.Revision++
		m.Issue = ""
		if !valid || store.Fresh(tx, user) != nil {
			m.Enabled = false
			m.Issue = "配置或授权已更新，已撤回来源。请重新授权启用。"
			if e := hideMount(tx, alias); e != nil {
				return e
			}
		} else if issue != nil {
			m.Issue = "目录不可读或超过扫描上限，请核对只读挂载与容量后重试。"
			if e := hideMount(tx, alias); e != nil {
				return e
			}
		} else {
			var files []folderFile
			if e := tx.Where("alias=?", alias).Find(&files).Error; e != nil {
				return e
			}
			previous := map[string]folderFile{}
			for _, f := range files {
				previous[f.Path] = f
				if _, ok := inputs[f.Path]; !ok && f.State != "withdrawn" {
					if e := withdrawFile(tx, &f, ""); e != nil {
						return e
					}
				}
			}
			names := []string{}
			for name := range inputs {
				names = append(names, name)
			}
			sort.Strings(names)
			changed, failed := 0, 0
			for _, name := range names {
				x, f := inputs[name], previous[name]
				if op == "retry" && f.State == "synced" && f.Digest == x.Digest && x.Issue == "" {
					continue
				}
				f.Alias = alias
				f.Path = name
				if x.Issue != "" {
					f.Attempts++
					f.Digest = x.Digest
					failed++
					if e := withdrawFile(tx, &f, x.Issue); e != nil {
						return e
					}
					continue
				}
				if f.State == "synced" && f.Digest == x.Digest && f.DocumentID != nil && op != "rebuild" && op != "enable" {
					continue
				}
				var d store.Document
				if f.DocumentID != nil {
					if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("managed").First(&d, *f.DocumentID).Error; e != nil {
						return e
					}
				}
				if d.ID == 0 || d.Retired || d.Body != x.Body || d.OwnerID != user.ID || d.Dept != cfg.Department || d.Level != cfg.Level {
					d.Managed = true
					d.Retired = false
					d.Revision++
					d.OwnerID = user.ID
					d.Title = agent.Clip(path.Base(name), 95)
					d.Body = x.Body
					d.Dept = cfg.Department
					d.Level = cfg.Level
					if e := tx.Save(&d).Error; e != nil {
						return e
					}
					changed++
				}
				if e := indexDocument(tx, d, nil); e != nil {
					return e
				}
				f.DocumentID = &d.ID
				f.Digest = x.Digest
				f.State = "synced"
				f.Issue = ""
				f.Attempts = 0
				if e := tx.Save(&f).Error; e != nil {
					return e
				}
			}
			if e := store.Audit(tx, user, "knowledge.folder.scan", fmt.Sprintf("%s · %d 文件 · %d 更新 · %d 异常", alias, len(inputs), changed, failed), "success", config.Random(8)); e != nil {
				return e
			}
		}
		return tx.Save(&m).Error
	})
}
func withdrawFile(tx *gorm.DB, f *folderFile, issue string) error {
	if f.DocumentID != nil {
		if e := tx.Model(&store.Document{}).Where("managed AND NOT retired AND id=?", *f.DocumentID).Updates(obj{"retired": true, "revision": gorm.Expr("revision+1")}).Error; e != nil {
			return e
		}
		if e := tx.Where("document_id=?", *f.DocumentID).Delete(&indexedChunk{}).Error; e != nil {
			return e
		}
	}
	f.State = "withdrawn"
	f.Issue = issue
	if issue != "" {
		f.State = "failed"
	}
	return tx.Save(f).Error
}
func (a *App) folderLoop(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		var list []folderSync
		if e := a.DB.WithContext(ctx).Where("enabled").Order("next_at").Find(&list).Error; e == nil {
			for _, m := range list {
				cfg, ok := a.Cfg.Services.LibraryFolders[m.Alias]
				if ok && m.Stamp == tokenHash(core.JSON(cfg)) && m.NextAt.After(time.Now()) {
					if u, e := flowUser(a.DB.WithContext(ctx), m.OwnerID, m.OwnerRevision); e == nil && a.maySync(u, m.Alias) {
						continue
					}
				}
				_ = a.scanMount(ctx, m, "periodic")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
