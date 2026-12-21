package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

type identitySource struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	SelfLink bool   `json:"selfLink"`
	cfg      config.OIDC
	service  *auth.SSO
}

func identitySources(c config.Config) []identitySource {
	out := []identitySource{}
	for _, v := range c.Services.IdentitySources() {
		out = append(out, identitySource{v.Code, v.Name, v.SelfLink, v, auth.NewSSO(v, c.PublicURL)})
	}
	return out
}
func (a *App) identity(code string) *identitySource {
	if code == "" {
		code = "default"
	}
	for i, p := range a.identities {
		if p.Code == code {
			return &a.identities[i]
		}
	}
	return nil
}

// Resolve the control-plane identity for all workspaces, including credentials
// minted in a child schema. Rebinding must not revive older API credentials.
func (a *App) identityValid(db *gorm.DB, id int64, issuer string, created time.Time) bool {
	for _, v := range a.identities {
		if v.cfg.Issuer != issuer {
			continue
		}
		if a.spaceID != 0 {
			db = a.spaces.control.DB.WithContext(db.Statement.Context)
		}
		q := db.Table("oidc_identities").Where("user_id=? AND issuer=? AND (managed OR ?)", id, issuer, v.SelfLink)
		if !created.IsZero() {
			q = q.Where("managed OR created_at<=?", created)
		}
		var n int64
		return q.Count(&n).Error == nil && n == 1
	}
	return false
}

func flowCookie(binding string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: "__Host-zh-oidc", Value: binding, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Path: "/", MaxAge: maxAge}
}
func (a *App) ssoStart(r *request) (any, error) {
	var p struct {
		Provider string `json:"provider"`
	}
	if r.Request.ContentLength != 0 {
		if e := r.BindJSON(&p); e != nil {
			return nil, e
		}
	}
	source := a.identity(p.Provider)
	if source == nil {
		return nil, core.Missing
	}
	session := ""
	if strings.HasSuffix(r.FullPath(), "/link/start") {
		var err error
		session, err = a.linkSession(r)
		if err != nil || !source.SelfLink {
			return nil, core.Denied
		}
	}
	if !a.limiter.Take("sso:"+r.ClientIP(), 80, 5*time.Minute) {
		return nil, core.Fail(429, "登录请求过多")
	}
	ctx, cancel := context.WithTimeout(r.Ctx(), 8*time.Second)
	defer cancel()
	redirect, binding, e := source.service.Start(ctx, session)
	if e != nil {
		return nil, e
	}
	http.SetCookie(r.Writer, flowCookie(binding, 300))
	return obj{"url": redirect}, nil
}
func (a *App) ssoCallback(r *request) (any, error) {
	code := r.Param("provider")
	source := a.identity(code)
	if source == nil || code == "default" {
		return nil, core.Missing
	}
	binding, _ := r.Cookie("__Host-zh-oidc")
	http.SetCookie(r.Writer, flowCookie("", -1))
	ctx, cancel := context.WithTimeout(r.Ctx(), 24*time.Second)
	defer cancel()
	values := r.Request.URL.Query()
	if len(values["state"]) == 1 && len(values["code"]) == 1 && len(values["iss"]) <= 1 && (!values.Has("iss") || r.Query("iss") == source.cfg.Issuer) && !values.Has("error") {
		sub, session, e := source.service.Finish(ctx, r.Query("state"), binding, r.Query("code"))
		if e == nil && session != "" && source.SelfLink {
			// The first-party session cookie is SameSite=Strict and intentionally not
			// needed on this redirect. No binding is made until local reauthentication.
			if a.links.put(session, source.Code, sub) {
				http.Redirect(r.Writer, r.Request, "/?sso=confirm", http.StatusSeeOther)
				return nil, nil
			}
		} else if e == nil && session == "" {
			old, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
			raw, e := source.service.Login(r.DB, sub, r.RID, old)
			if e == nil {
				a.cookie(r, raw, int(auth.Lifetime.Seconds()))
				http.Redirect(r.Writer, r.Request, "/", http.StatusSeeOther)
				return nil, nil
			}
		}
	}
	_ = store.Audit(r.DB, core.Actor{}, "sso.login", "企业身份 · "+source.Code, "denied", r.RID)
	http.Redirect(r.Writer, r.Request, "/?sso=denied", http.StatusSeeOther)
	return nil, nil
}

type linkIntent struct {
	Code    string    `json:"code"`
	Subject string    `json:"subject"`
	Ticket  string    `json:"ticket"`
	Until   time.Time `json:"until"`
}
type linkStore struct {
	sync.Mutex
	values map[string]linkIntent
}

func (b *linkStore) put(session, code, sub string) bool {
	b.Lock()
	defer b.Unlock()
	if b.values == nil {
		b.values = map[string]linkIntent{}
	}
	now := time.Now()
	for k, v := range b.values {
		if !v.Until.After(now) {
			delete(b.values, k)
		}
	}
	if len(b.values) >= 2048 {
		return false
	}
	b.values[session] = linkIntent{code, sub, config.Random(24), now.Add(3 * time.Minute)}
	return true
}
func (b *linkStore) get(session, ticket string) *linkIntent {
	b.Lock()
	defer b.Unlock()
	v, ok := b.values[session]
	if !ok || !v.Until.After(time.Now()) {
		delete(b.values, session)
		return nil
	}
	if ticket != "" {
		if ticket != v.Ticket {
			return nil
		}
		delete(b.values, session)
	}
	return &v
}
func (a *App) linkSession(r *request) (string, error) {
	raw, _ := r.Cookie("zh_session" + a.Cfg.SessionSuffix)
	if a.spaceID != 0 || r.Token != nil || r.Actor.MustChange || !r.Actor.Active || r.Actor.SSO || len(raw) != 64 {
		return "", core.Denied
	}
	return auth.Digest(raw), nil
}
func (a *App) identityLinks(r *request) (any, error) {
	session, err := a.linkSession(r)
	if err != nil {
		return nil, err
	}
	var items []struct {
		ID        int64     `json:"id"`
		Issuer    string    `json:"-"`
		Code      string    `json:"code" gorm:"-"`
		CreatedAt time.Time `json:"createdAt"`
	}
	if err := r.DB.Table("oidc_identities").Select("id,issuer,created_at").Where("user_id=? AND NOT managed", r.Actor.ID).Order("id").Find(&items).Error; err != nil {
		return nil, err
	}
	for i, x := range items {
		for _, p := range a.identities {
			if x.Issuer == p.cfg.Issuer {
				items[i].Code = p.Code
			}
		}
	}
	return obj{"items": items, "pending": a.links.get(session, "")}, nil
}
func (a *App) linkIdentity(r *request) (any, error) {
	session, err := a.linkSession(r)
	if err != nil {
		return nil, err
	}
	var p struct {
		Password string `json:"password"`
		Ticket   string `json:"ticket"`
		ID       int64  `json:"id"`
		Confirm  bool   `json:"confirm"`
	}
	if e := r.BindJSON(&p); e != nil {
		return nil, e
	}
	remove := strings.HasSuffix(r.FullPath(), "/unlink")
	if !p.Confirm || p.Password == "" || len(p.Password) > 72 || remove && (p.ID < 1 || p.Ticket != "") || !remove && (p.ID != 0 || len(p.Ticket) != 48) {
		return nil, core.Bad("请核对身份并输入本地密码确认")
	}
	if !a.limiter.Take("link-pw:"+r.Actor.Login, 6, 15*time.Minute) {
		return nil, core.Fail(429, "操作过于频繁")
	}
	op := "sso.link"
	if remove {
		op = "sso.unlink"
	}
	err = r.DB.Transaction(func(tx *gorm.DB) error {
		var u store.User
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND revision=? AND active AND NOT must_change AND sso_subject=''", r.Actor.ID, r.Actor.Revision).Take(&u).Error; e != nil {
			return core.Denied
		}
		if u.LockedUntil != nil && u.LockedUntil.After(time.Now()) || bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(p.Password)) != nil {
			return core.Denied
		}
		var n int64
		if e := tx.Model(&store.Session{}).Where("id=? AND user_id=? AND revision=? AND expires_at>now() AND issuer=''", session, u.ID, u.Revision).Count(&n).Error; e != nil || n != 1 {
			return core.Denied
		}
		if remove {
			var v struct{ Issuer string }
			if e := tx.Table("oidc_identities").Where("id=? AND user_id=? AND NOT managed", p.ID, u.ID).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&v).Error; e != nil {
				return e
			}
			if e := tx.Exec("DELETE FROM oidc_identities WHERE id=? AND user_id=? AND NOT managed", p.ID, u.ID).Error; e != nil {
				return e
			}
			if e := tx.Where("user_id=? AND issuer=?", u.ID, v.Issuer).Delete(&store.Session{}).Error; e != nil {
				return e
			}
		} else {
			v := a.links.get(session, p.Ticket)
			if v == nil {
				return core.Bad("确认已过期，请重新验证企业身份")
			}
			src := a.identity(v.Code)
			if src == nil || !src.SelfLink {
				return core.Denied
			}
			if e := tx.Exec("INSERT INTO oidc_identities(user_id,issuer,subject) VALUES (?,?,?)", u.ID, src.cfg.Issuer, v.Subject).Error; e != nil {
				return e
			}
		}
		return r.Audit(tx, op, "本人企业身份")
	})
	if err != nil {
		_ = store.Audit(r.DB, r.Actor, op, "本人企业身份", "denied", r.RID)
	}
	return obj{"ok": err == nil}, err
}
