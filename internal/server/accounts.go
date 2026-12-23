package server

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

func (a *App) info(r *request) (any, error) {
	raw, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	return obj{"oidc": len(a.identities) > 0, "providers": a.identities, "hasSession": raw != "", "demo": a.Cfg.Demo, "publicNetwork": a.Cfg.PublicNetwork, "version": config.Version, "ready": a.ready.Load(), "model": a.services().Model.Endpoint != "", "weknora": a.Cfg.Services.Knowledge.Endpoint != ""}, nil
}
func (a *App) cookie(r *request, value string, max int) {
	http.SetCookie(r.Writer, &http.Cookie{Name: "zh_session" + a.Cfg.SessionSuffix, Value: value, MaxAge: max, Path: "/", HttpOnly: true, Secure: a.Cfg.Secure, SameSite: http.SameSiteStrictMode})
}
func (a *App) login(r *request) (any, error) {
	if !a.limiter.Take("login:"+r.ClientIP(), 120, time.Minute) {
		return nil, core.Fail(429, "尝试过多，请稍后登录")
	}
	var p struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Demo     bool   `json:"demo"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	p.Login = strings.ToLower(strings.TrimSpace(p.Login))
	if len(p.Login) > 48 || len(p.Password) > 72 {
		return nil, core.Bad("账号或密码长度不正确")
	}
	if p.Demo && (!a.Cfg.Demo || (p.Login != "admin" && p.Login != "chen" && p.Login != "lin" && p.Login != "zhou")) {
		return nil, core.Denied
	}
	if !a.limiter.Take("user-login:"+p.Login, 35, 5*time.Minute) {
		return nil, core.Fail(429, "尝试过多，请稍后登录")
	}
	old, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	u, raw, e := auth.Login(r.DB, p.Login, p.Password, p.Demo, r.RID, old)
	if e != nil {
		return nil, e
	}
	phase, e := a.setupPhase(r.DB, u)
	if e != nil {
		return nil, e
	}
	a.cookie(r, raw, int(auth.Lifetime.Seconds()))
	return obj{"setup": phase, "user": u, "csrf": auth.CSRF(a.Cfg.Key, raw)}, nil
}
func (a *App) logout(r *request) (any, error) {
	raw, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	a.cookie(r, "", -1)
	return obj{"ok": true}, r.DB.Transaction(func(tx *gorm.DB) error {
		if e := tx.Delete(&store.Session{}, "id = ?", auth.Digest(raw)).Error; e != nil {
			return e
		}
		return r.Audit(tx, "logout", "会话")
	})
}
func (a *App) me(r *request) (any, error) {
	if a.spaceID > 0 {
		if err := r.DB.Table("public.workspaces").Select("name").Where("id=? AND enabled", a.spaceID).Scan(&r.Actor.SpaceName).Error; err != nil {
			return nil, err
		}
		if err := store.Fresh(r.DB, r.Actor); err != nil {
			return nil, err
		}
	}
	raw, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	phase, e := a.setupPhase(r.DB, r.Actor)
	if e != nil {
		return nil, e
	}
	return obj{"setup": phase, "user": r.Actor, "csrf": auth.CSRF(a.Cfg.Key, raw)}, nil
}
func (a *App) password(r *request) (any, error) {
	var p struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	if !a.limiter.Take("pw:"+r.Actor.Login, 6, 15*time.Minute) {
		return nil, core.Fail(429, "操作过于频繁")
	}
	e := auth.Change(r.DB, r.Actor, p.Old, p.New, r.RID)
	if e == nil {
		a.cookie(r, "", -1)
	}
	return obj{"ok": true}, e
}
func (a *App) users(r *request) (any, error) {
	items := []store.User{}
	directory := r.Actor.Can("system:user:view")
	preview := r.Actor.Can("system:policy:preview")
	q := r.DB.Omit("Password", "Failures", "LockedUntil").Order("id")
	if directory && !preview && !r.Actor.Admin() {
		q = q.Where("dept=?", r.Actor.Dept)
	}
	if !directory && !preview {
		q = q.Where("active AND NOT must_change AND dept = ?", r.Actor.Dept)
	}
	if e := q.Find(&items).Error; e != nil {
		return nil, e
	}
	type profile struct {
		core.Actor
		Subject  string `json:"subject,omitempty"`
		Provider string `json:"provider,omitempty"`
		*assignment
	}
	var all map[int64]*assignment
	if directory || preview {
		ids := []int64{}
		for _, u := range items {
			ids = append(ids, u.ID)
		}
		var err error
		all, err = readAssignments(r.DB, ids)
		if err != nil {
			return nil, err
		}
	}
	res := []profile{}
	for _, u := range items {
		v := u.Actor
		if !directory && !preview && u.ID != r.Actor.ID {
			v.Login = ""
			v.Revision = 0
			v.MustChange = false
		}
		subject := ""
		if directory {
			if r.Actor.Admin() {
				subject = u.SSOSubject
			}
			v.SSO = u.SSOSubject != ""
		}
		provider := ""
		if subject != "" {
			for _, p := range a.identities {
				if p.cfg.Issuer == u.SSOIssuer {
					provider = p.Code
				}
			}
		}
		res = append(res, profile{v, subject, provider, all[u.ID]})
	}
	return res, nil
}
func (a *App) saveUser(r *request) (any, error) {
	var p struct {
		core.Actor
		assignment
		Provider string `json:"provider"`
		Subject  string `json:"subject"`
		Password string `json:"password"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	p.Login = strings.ToLower(p.Login)
	if p.RoleIDs != nil {
		p.Role = "member"
	}
	if !p.Valid() {
		return nil, core.Bad("检查成员姓名、账号、角色和部门。账号仅限英文、数字及 ._-")
	}
	create := r.Request.Method == http.MethodPost
	if p.Subject != "" && !r.Actor.Admin() {
		return nil, core.Denied
	}
	if p.Subject != "" && (!core.Text(p.Subject, 255) || p.Password != "" || create && a.identity(p.Provider) == nil) {
		return nil, core.Bad("请检查企业身份绑定，不支持同时设置密码")
	}
	p.SSO = p.Subject != ""
	if create && p.Password == "" && !p.SSO {
		return nil, core.Bad("请填写初始密码")
	}
	var hash string
	var e error
	if p.Password != "" {
		hash, e = auth.Hash(p.Password)
		if e != nil {
			return nil, e
		}
	}
	var u store.User
	e = r.manage(func(tx *gorm.DB) error {
		if create {
			if err := r.checkAssignments(tx, nil, &p.Actor, &p.assignment, false); err != nil {
				return err
			}
			p.ID = 0
			p.MustChange = !p.SSO
			p.Revision = 1
			u = store.User{Actor: p.Actor, Password: hash}
			if p.SSO {
				u.SSOIssuer = a.identity(p.Provider).cfg.Issuer
				u.SSOSubject = p.Subject
				u.Password = "!"
			}
			if e := tx.Create(&u).Error; e != nil {
				return e
			}
			if p.SSO {
				if err := tx.Exec("INSERT INTO oidc_identities(user_id,issuer,subject,managed) VALUES(?,?,?,true)", u.ID, u.SSOIssuer, u.SSOSubject).Error; err != nil {
					return err
				}
			}
			if err := persistAssignments(tx, u.ID, p.assignment); err != nil {
				return err
			}
			return r.auditAccess(tx, "user.create", fmt.Sprintf("%s · %s · 角色 %v", p.Login, p.Dept, p.RoleIDs), nil, userState(u.Actor, &p.assignment))
		}
		if r.ID() == r.Actor.ID {
			return core.Bad("如需调整自己的权限，请由其他管理员操作")
		}
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&u, r.ID()).Error; e != nil {
			return e
		}
		if !r.Actor.Admin() && u.SSOSubject != "" {
			return core.Denied
		}
		if p.Revision != u.Revision || p.Login != u.Login || u.SSOSubject != p.Subject || p.Provider != "" && (a.identity(p.Provider) == nil || a.identity(p.Provider).cfg.Issuer != u.SSOIssuer) {
			return core.Conflict
		}
		if err := r.checkAssignments(tx, &u, &p.Actor, &p.assignment, hash != ""); err != nil {
			return err
		}
		if u.Role == "admin" && (p.Role != "admin" || !p.Active) {
			var n int64
			if e := tx.Model(&store.User{}).Where("role='admin' AND active AND NOT must_change AND id!=?", u.ID).Count(&n).Error; e != nil {
				return e
			}
			if n == 0 {
				return core.Bad("至少保留一名有效管理员")
			}
		}
		if a.Cfg.Demo && slices.Contains([]string{"admin", "lin", "chen", "zhou"}, p.Login) && (len(p.RoleIDs) != 1 || p.Limits.Selected || p.Limits.Documents != nil || p.Limits.Agents != nil || !singleBuiltin(tx, p.RoleIDs, u.Role)) {
			return core.Bad("演示账号不可重新分配")
		}
		if a.Cfg.Demo && (p.Login == "admin" || p.Login == "lin" || p.Login == "chen" || p.Login == "zhou") && (p.Role != u.Role || p.Dept != u.Dept || !p.Active || hash != "") {
			return core.Bad("内置演示身份固定，请新建测试成员")
		}
		previous, err := readState(tx, u.Actor)
		if err != nil {
			return err
		}
		old := u.Role + "/" + u.Dept
		u.Role = p.Role
		u.Dept = p.Dept
		u.Name = p.Name
		u.SSO = u.SSOSubject != ""
		u.Revision++
		u.Active = p.Active
		u.Failures = 0
		u.LockedUntil = nil
		if hash != "" {
			u.Password = hash
			u.MustChange = true
		}
		if e := tx.Save(&u).Error; e != nil {
			return e
		}
		if e := tx.Delete(&store.Session{}, "user_id=?", u.ID).Error; e != nil {
			return e
		}
		if err := persistAssignments(tx, u.ID, p.assignment); err != nil {
			return err
		}
		return r.auditAccess(tx, "user.update", fmt.Sprintf("%s %s → %s/%s active=%t reset=%t · 角色 %v · 岗位 %v", u.Login, old, u.Role, u.Dept, u.Active, hash != "", p.RoleIDs, p.PositionIDs), previous, userState(u.Actor, &p.assignment))
	})
	return u.Actor, e
}
func (a *App) events(r *request) (any, error) {
	n, _ := strconv.Atoi(r.Query("page"))
	if n < 1 || n > 100000 {
		n = 1
	}
	q := r.DB.Model(&store.Event{})
	if r.FullPath() == "/api/system/logins" {
		q = q.Where("action IN ?", []string{"login", "sso.login", "sso.denied", "logout"})
	}
	if status := r.Query("outcome"); status != "" {
		q = q.Where("outcome=?", status)
	}
	if action := r.Query("action"); action != "" {
		q = q.Where("action=?", action)
	}
	if kw := strings.TrimSpace(r.Query("q")); kw != "" && len(kw) <= 150 {
		x := "%" + kw + "%"
		q = q.Where("action ILIKE ? OR target ILIKE ? OR actor_name ILIKE ? OR request_id ILIKE ?", x, x, x, x)
	}
	var total int64
	if e := q.Count(&total).Error; e != nil {
		return nil, e
	}
	type eventView struct {
		store.Event
		HasChange bool `json:"hasChange"`
	}
	items := []eventView{}
	q = q.Select("events.*,EXISTS(SELECT 1 FROM access_changes c WHERE c.event_id=events.id) AS has_change")
	if e := q.Order("id desc").Limit(40).Offset((n - 1) * 40).Find(&items).Error; e != nil {
		return nil, e
	}
	return obj{"items": items, "total": total}, nil
}
