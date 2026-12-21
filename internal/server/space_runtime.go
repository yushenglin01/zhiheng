package server

import (
	"context"
	"errors"
	"fmt"
	"gorm.io/gorm"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/store"
)

// The default app retains the original pool. Each additional app has a separate
// fixed search_path, runtime identity, leader lease, queue and cancellation map.
type spaceHub struct {
	control *App
	mu      sync.Mutex
	ctx     context.Context
	entries map[int64]*spaceRuntime
}
type spaceRuntime struct {
	app     *App
	handler http.Handler
	stop    context.CancelFunc
	done    chan struct{}
}

func spaceWorkerLease(id int64) int64 { return 716340000 + id }
func (a *App) workspaceLease() int64 {
	if a.spaceID == 0 {
		return 716338104
	}
	return spaceWorkerLease(a.spaceID)
}
func (a *App) currentSession(db *gorm.DB, raw string) (core.Actor, error) {
	if a.spaceID == 0 {
		return auth.Current(db, raw)
	}
	parent := a.spaces.control.DB.WithContext(db.Statement.Context)
	actual, e := auth.Current(parent, raw)
	if e != nil {
		return core.Actor{}, e
	}
	if actual.MustChange || !actual.Active {
		return core.Actor{}, core.Denied
	}
	var u store.User
	e = db.Table("users u").Select("u.*").Joins("JOIN public.workspace_members sm ON sm.space_id=u.space_id AND sm.user_id=u.id AND sm.enabled AND sm.seat=u.space_role").Joins("JOIN public.workspaces w ON w.id=u.space_id AND w.enabled").Where("u.id=? AND u.space_id=? AND u.active AND NOT u.must_change AND u.login=?", actual.ID, a.spaceID, actual.Login).First(&u).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return core.Actor{}, core.Denied
	}
	if e != nil {
		return core.Actor{}, e
	}
	u.SSO = actual.SSO
	u.Issuer = actual.Issuer
	return u.Actor, nil
}
func (h *spaceHub) open(ctx context.Context, id int64) (*spaceRuntime, error) {
	if id < 1 || id > store.SpaceSlots {
		return nil, core.Denied
	}
	var count int64
	db := h.control.DB.WithContext(ctx)
	if err := db.Model(&space{}).Where("id=? AND enabled", id).Count(&count).Error; err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, core.Denied
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.ctx == nil || h.ctx.Err() != nil {
		return nil, core.EngineDown
	}
	if item, ok := h.entries[id]; ok {
		return item, nil
	}
	if !store.PreparedSpace(db, id) {
		return nil, core.EngineDown
	}
	cfg := h.control.Cfg
	cfg.Services = cfg.Services.ForSpace(id)
	tenant, e := store.OpenSpace(ctx, cfg.DB, id)
	if e != nil {
		return nil, e
	}
	app := newRuntime(tenant, cfg, h.control.Rill.ForSpace(id))
	app.spaces = h
	app.spaceID = id
	app.planners = h.control.planners
	run, stop := context.WithCancel(h.ctx)
	v := &spaceRuntime{app: app, stop: stop, done: make(chan struct{}), handler: app.routes()}
	h.entries[id] = v
	go func() {
		defer close(v.done)
		app.Work(run)
		raw, _ := tenant.DB()
		_ = raw.Close()
	}()
	return v, nil
}
func (h *spaceHub) closeSpace(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if v := h.entries[id]; v != nil {
		v.stop()
		delete(h.entries, id)
	}
}
func (h *spaceHub) monitor(ctx context.Context) {
	h.mu.Lock()
	h.ctx = ctx
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.ctx = nil
		active := h.entries
		h.entries = map[int64]*spaceRuntime{}
		h.mu.Unlock()
		for _, v := range active {
			v.stop()
		}
		for _, v := range active {
			<-v.done
		}
	}()
	ticker := time.NewTicker(8 * time.Second)
	defer ticker.Stop()
	for {
		var ids []int64
		if e := h.control.DB.WithContext(ctx).Model(&space{}).Where("enabled").Pluck("id", &ids).Error; e == nil {
			active := map[int64]bool{}
			for _, id := range ids {
				active[id] = true
				if _, e = h.open(ctx, id); e != nil && ctx.Err() == nil {
					slog.Warn("workspace not ready", "workspace", id, "type", fmt.Sprintf("%T", e))
				}
			}
			h.mu.Lock()
			for id, v := range h.entries {
				if !active[id] {
					v.stop()
					delete(h.entries, id)
				}
			}
			h.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func parseSpacePath(p string) (int64, string, bool) {
	if !strings.HasPrefix(p, "/api/w/") {
		return 0, "", false
	}
	key, tail, ok := strings.Cut(strings.TrimPrefix(p, "/api/w/"), "/")
	id, err := strconv.ParseInt(key, 10, 64)
	if !ok || err != nil || id < 1 || id > store.SpaceSlots || strconv.FormatInt(id, 10) != key || tail == "" || strings.Contains(tail, "..") || strings.HasPrefix(tail, "/") || strings.Contains(tail, "//") || strings.HasSuffix(tail, "/") {
		return 0, "", false
	}
	return id, "/api/" + tail, true
}
func spaceFailure(w http.ResponseWriter, err error) {
	rid := config.Random(8)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Request-ID", rid)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	code, msg := core.Public(err)
	w.WriteHeader(code)
	_, _ = w.Write([]byte(core.JSON(obj{"requestId": rid, "error": msg})))
}
func (a *App) workspaceRouter(base http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/w/") {
			base.ServeHTTP(w, r)
			return
		}
		id, path, ok := parseSpacePath(r.URL.Path)
		if !ok || r.URL.RawPath != "" || a.spaces == nil {
			spaceFailure(w, core.Missing)
			return
		}
		// Identity lifecycle always belongs to the control plane.
		if path == "/api/login" || path == "/api/logout" || path == "/api/password" || strings.HasPrefix(path, "/api/sso/") || strings.HasPrefix(path, "/api/workspaces") || strings.HasPrefix(path, "/api/users") && r.Method != http.MethodGet {
			spaceFailure(w, core.Denied)
			return
		}
		app, e := a.spaces.open(r.Context(), id)
		if e != nil {
			spaceFailure(w, e)
			return
		}
		req := r.Clone(r.Context())
		req.URL.Path = path
		req.URL.RawPath = ""
		app.handler.ServeHTTP(w, req)
	})
}
func (a *App) spaceFeed(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.PathValue("space"), 10, 64)
	if e != nil || id < 1 || a.spaces == nil {
		http.NotFound(w, r)
		return
	}
	v, e := a.spaces.open(r.Context(), id)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	v.app.feed(w, r)
}
