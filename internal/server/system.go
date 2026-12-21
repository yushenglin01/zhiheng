package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/http"
	"slices"
	"time"

	"zhiheng/internal/access"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func (a *App) systemRoutes(api *gin.RouterGroup) {
	api.GET("/access", a.wrap("session", a.permissionSet))
	group := api.Group("/system")
	for _, x := range []struct {
		method, path, code string
		handler            endpoint
	}{
		{"GET", "/catalog", "system:role:view|system:user:view|system:policy:view|system:menu:view", a.catalog},
		{"GET", "/roles", "system:role:view|system:user:view|system:policy:view", a.roles},
		{"POST", "/roles", "system:role:create", a.saveRole},
		{"PUT", "/roles/:id", "system:role:update|system:role:grant", a.saveRole},
		{"DELETE", "/roles/:id", "system:role:delete", a.removeRole},
		{"GET", "/menus", "system:menu:view", a.menus},
		{"POST", "/menus", "system:menu:update", a.saveMenu},
		{"PUT", "/menus/:id", "system:menu:update", a.saveMenu},
		{"DELETE", "/menus/:id", "system:menu:update", a.deleteMenu},
		{"GET", "/departments", "system:department:view|system:position:view|system:user:view|system:role:view|system:policy:view|data:metric:view", a.departments},
		{"POST", "/departments", "system:department:create", a.saveDepartment},
		{"PUT", "/departments/:id", "system:department:update", a.saveDepartment},
		{"DELETE", "/departments/:id", "system:department:delete", a.deleteDepartment},
		{"GET", "/positions", "system:position:view|system:user:view", a.positions},
		{"POST", "/positions", "system:position:create", a.savePosition},
		{"PUT", "/positions/:id", "system:position:update", a.savePosition},
		{"DELETE", "/positions/:id", "system:position:delete", a.deletePosition},
		{"GET", "/effective/:id", "system:policy:preview", a.effective},
		{"POST", "/effective/:id/check", "system:policy:preview", a.checkEffective},
		{"GET", "/changes/:id", "system:audit:view", a.changeDetail},
		{"POST", "/users/:id/archive", "system:user:delete", a.archive},
		{"GET", "/sessions", "system:session:view", a.sessions},
		{"DELETE", "/sessions/:id", "system:session:revoke", a.revokeSession},
		{"GET", "/logins", "system:login:view", a.events},
		{"GET", "/settings", "system:setting:view", a.site},
		{"PUT", "/settings", "system:setting:update", a.saveSite},
	} {
		group.Handle(x.method, x.path, a.wrap(x.code, x.handler))
	}
}

// Serialize administration changes and recheck the operator after acquiring
// the lock. Data queries do not take this advisory lock.
func (r *request) manage(fn func(*gorm.DB) error) error {
	return r.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(716338111)").Error; err != nil {
			return err
		}
		if err := store.Fresh(tx, r.Actor); err != nil {
			return err
		}
		return fn(tx)
	})
}

type revisionBody struct {
	Revision int64 `json:"revision"`
}

func (r *request) remove(fn func(*gorm.DB, int64) error) (any, error) {
	var p revisionBody
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error { return fn(tx, p.Revision) })
}
func invalidateUsers(tx *gorm.DB, ids *gorm.DB) error {
	if e := tx.Exec("UPDATE users SET revision=revision+1,updated_at=now() WHERE id IN (?)", ids).Error; e != nil {
		return e
	}
	return tx.Exec("DELETE FROM sessions WHERE user_id IN (?)", ids).Error
}

type menu struct {
	ID       int64   `json:"id"`
	Page     *string `json:"page"`
	ParentID *int64  `json:"parentId"`
	Name     string  `json:"name"`
	Icon     string  `json:"icon"`
	Sort     int     `json:"sort"`
	Visible  bool    `json:"visible"`
	Revision int64   `json:"revision"`
}

func (menu) TableName() string { return "access_menus" }
func allMenus(db *gorm.DB) ([]menu, error) {
	list := []menu{}
	err := db.Order("sort,id").Find(&list).Error
	return list, err
}
func (a *App) menus(r *request) (any, error) { return allMenus(r.DB) }
func (a *App) permissionSet(r *request) (any, error) {
	if e := access.Resolve(r.DB, &r.Actor); e != nil {
		if e == core.Denied && !r.Actor.MustChange {
			return obj{"codes": []string{}, "pages": []access.Page{}, "roles": []string{}, "menus": []menu{}, "site": siteOptions{Title: "知衡"}}, store.Fresh(r.DB, r.Actor)
		}
		return nil, e
	}
	menus, err := allMenus(r.DB)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	pages := []access.Page{}
	for _, p := range access.Pages {
		if r.Actor.Can(p.Permission) {
			allowed[p.Key] = true
			p.Actions = nil
			pages = append(pages, p)
		}
	}
	items := []menu{}
	for _, m := range menus {
		if m.Page == nil || allowed[*m.Page] {
			items = append(items, m)
		}
	}
	roles := []string{}
	for _, g := range r.Actor.Access.Grants {
		roles = append(roles, g.Code)
	}
	site, err := loadSite(r.DB)
	if err != nil {
		return nil, err
	}
	features, err := myFeatures(r.DB, r.Actor.ID)
	if err != nil {
		return nil, err
	}
	return obj{"features": features, "codes": r.Actor.Access.Codes, "roles": roles, "menus": items, "pages": pages, "site": site}, store.Fresh(r.DB, r.Actor)
}
func (a *App) saveMenu(r *request) (any, error) {
	var m menu
	if err := r.BindJSON(&m); err != nil {
		return nil, err
	}
	if !core.Text(m.Name, 24) || m.Sort < 0 || m.Sort > 9999 || !slices.Contains([]string{"", "home", "chart", "folder", "settings", "star", "book", "database", "shield", "users", "grid", "bot", "tools"}, m.Icon) {
		return nil, core.Bad("请检查菜单名称、图标或顺序")
	}
	create := r.Request.Method == http.MethodPost
	err := r.manage(func(tx *gorm.DB) error {
		if create {
			if m.Page != nil || m.ParentID != nil {
				return core.Bad("只允许新建目录，页面从已注册模块中选择")
			}
			m.ID = 0
			m.Revision = 1
		} else {
			var old menu
			if e := tx.First(&old, r.ID()).Error; e != nil {
				return e
			}
			if m.Revision != old.Revision {
				return core.Conflict
			}
			m.ID = old.ID
			m.Page = old.Page
			m.Revision++
			if m.Page != nil {
				if m.ParentID == nil {
					return core.Bad("请选择目录")
				}
				var group menu
				if e := tx.Where("page IS NULL").First(&group, *m.ParentID).Error; e != nil {
					return core.Bad("无效目录")
				}
				if *m.Page == "menus" && (!group.Visible || !m.Visible) {
					return core.Bad("菜单管理入口需要保持可见")
				}
			} else {
				if m.ParentID != nil {
					return core.Bad("只支持一级目录")
				}
				var n int64
				if e := tx.Model(&menu{}).Where("parent_id=? AND page='menus'", m.ID).Count(&n).Error; e != nil {
					return e
				}
				if n > 0 && !m.Visible {
					return core.Bad("包含菜单管理的目录需保持可见")
				}
			}
		}
		if e := tx.Save(&m).Error; e != nil {
			return e
		}
		return r.Audit(tx, "menu.save", fmt.Sprintf("%s · #%d · 可见=%t", m.Name, m.ID, m.Visible))
	})
	return m, err
}
func (a *App) deleteMenu(r *request) (any, error) {
	return r.remove(func(tx *gorm.DB, rev int64) error {
		var m menu
		if e := tx.First(&m, r.ID()).Error; e != nil {
			return e
		}
		if rev != m.Revision {
			return core.Conflict
		}
		if m.Page != nil {
			return core.Bad("内置页面仅支持隐藏")
		}
		var n int64
		if e := tx.Model(&menu{}).Where("parent_id=?", m.ID).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return core.Bad("请先移走该目录下的页面")
		}
		if e := tx.Delete(&m).Error; e != nil {
			return e
		}
		return r.Audit(tx, "menu.delete", m.Name)
	})
}

type siteOptions struct {
	Title    string `json:"title"`
	Notice   string `json:"notice"`
	Help     string `json:"help"`
	Revision int64  `json:"revision"`
}

func loadSite(db *gorm.DB) (siteOptions, error) {
	opt := siteOptions{Title: "知衡"}
	var s store.Setting
	err := db.Where("key=?", "site.options").First(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return opt, nil
	}
	if err != nil {
		return opt, err
	}
	err = json.Unmarshal([]byte(s.Value), &opt)
	return opt, err
}
func (a *App) site(r *request) (any, error) { return loadSite(r.DB) }
func (a *App) saveSite(r *request) (any, error) {
	var v siteOptions
	if err := r.BindJSON(&v); err != nil {
		return nil, err
	}
	if !core.Text(v.Title, 12) || v.Notice != "" && !core.Text(v.Notice, 160) || v.Help != "" && !core.Text(v.Help, 100) {
		return nil, core.Bad("请检查站点名称、公告和帮助信息")
	}
	err := r.manage(func(tx *gorm.DB) error {
		old, e := loadSite(tx)
		if e != nil {
			return e
		}
		if v.Revision != old.Revision {
			return core.Conflict
		}
		v.Revision++
		if e = tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&store.Setting{Key: "site.options", Value: core.JSON(v)}).Error; e != nil {
			return e
		}
		return r.Audit(tx, "site.update", fmt.Sprintf("%s · v%d", v.Title, v.Revision))
	})
	return v, err
}
func (a *App) sessions(r *request) (any, error) {
	type sessionInfo struct {
		ID      int64     `json:"id"`
		Name    string    `json:"name"`
		Login   string    `json:"login"`
		Dept    string    `json:"department"`
		Count   int       `json:"count"`
		Last    time.Time `json:"last"`
		Expires time.Time `json:"expires"`
	}
	list := []sessionInfo{}
	err := r.DB.Raw(`SELECT u.id,u.name,u.login,u.dept,count(*) AS count,max(s.created_at) AS last,max(s.expires_at) AS expires
 FROM users u JOIN sessions s ON s.user_id=u.id AND s.revision=u.revision
 WHERE u.active AND s.expires_at>now() AND (? OR (u.dept=? AND u.role<>'admin')) GROUP BY u.id ORDER BY last DESC`, r.Actor.Admin(), r.Actor.Dept).Scan(&list).Error
	return list, err
}
func (a *App) revokeSession(r *request) (any, error) {
	if r.Actor.ID == r.ID() {
		return nil, core.Bad("请通过个人菜单退出当前账号")
	}
	return obj{"ok": true}, r.manage(func(tx *gorm.DB) error {
		var u store.User
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, r.ID()).Error; e != nil {
			return e
		}
		if !r.Actor.Admin() && (u.Admin() || u.Dept != r.Actor.Dept) {
			return core.Denied
		}
		if err := tx.Where("user_id=?", u.ID).Delete(&store.Session{}).Error; err != nil {
			return err
		}
		return r.Audit(tx, "session.revoke", u.Login)
	})
}
