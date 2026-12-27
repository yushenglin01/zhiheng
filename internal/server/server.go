package server

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"zhiheng/internal/access"
	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/core"
	"zhiheng/internal/planning"
	"zhiheng/internal/rill"
	"zhiheng/internal/store"
	"zhiheng/internal/ui"
)

type App struct {
	toolWorker    *toolWorker
	nativeBots    sync.Map
	factSync      sync.Mutex
	registry      atomic.Pointer[connectionSnapshot]
	registryWrite sync.Mutex
	spaceID       int64
	spaces        *spaceHub
	planners      planning.Registry
	modelHealth   sync.Map
	checkLock     sync.Mutex
	probeQueue    chan struct{}
	drafts        sync.Map
	streams       sync.Map
	streamSlots   chan struct{}
	aiCancel      sync.Map
	mediaCancel   sync.Map
	DB            *gorm.DB
	Cfg           config.Config
	Rill          *rill.Client
	identities    []identitySource
	links         linkStore
	limiter       auth.Limiter
	running       atomic.Bool
	ready         atomic.Bool
	lastTick      atomic.Int64
	querySlots    chan struct{}
	queryQueue    chan struct{}
}

func New(db *gorm.DB, c config.Config, engine *rill.Client) *App {
	a := newRuntime(db, c, engine)
	a.spaces = &spaceHub{control: a, entries: map[int64]*spaceRuntime{}}
	return a
}
func newRuntime(db *gorm.DB, c config.Config, engine *rill.Client) *App {
	return &App{toolWorker: newToolWorker(c.Services.ToolWorker), probeQueue: make(chan struct{}, 1), planners: planning.NewRegistry(), streamSlots: make(chan struct{}, 48), DB: db, Cfg: c, Rill: engine, identities: identitySources(c), querySlots: make(chan struct{}, 16), queryQueue: make(chan struct{}, 64)}
}

type request struct {
	*gin.Context
	Token *devToken
	Actor core.Actor
	DB    *gorm.DB
	RID   string
}

func (r *request) ID() int64 {
	n, e := strconv.ParseInt(r.Param("id"), 10, 64)
	if e != nil || n < 1 {
		return -1
	}
	return n
}
func (r *request) Ctx() context.Context { return r.Request.Context() }
func (r *request) BindJSON(v any) error {
	dec := json.NewDecoder(r.Request.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(v) != nil || dec.Decode(new(any)) != io.EOF {
		return core.Bad("请求格式错误或大小超过限制")
	}
	return nil
}
func (r *request) Audit(tx *gorm.DB, action, target string) error {
	if r.Token != nil {
		target = fmt.Sprintf("令牌 #%d · %s", r.Token.ID, target)
	}
	return store.Audit(tx, r.Actor, action, target, "success", r.RID)
}

type obj = map[string]any
type endpoint func(*request) (any, error)

func sendError(c *gin.Context, err error, rid string) {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = core.Missing
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		err = core.Fail(409, "记录已存在或任务正在执行")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		err = core.Fail(504, "服务超时，请稍后再试")
	}
	code, msg := core.Public(err)
	if code == 500 {
		slog.Error("internal error", "request", rid, "type", fmt.Sprintf("%T", err))
	}
	c.AbortWithStatusJSON(code, obj{"error": msg, "requestId": rid})
}
func (a *App) wrap(level string, f endpoint) gin.HandlerFunc {
	return func(c *gin.Context) {
		rid := c.GetString("rid")
		if id := c.Param("id"); id != "" {
			if value, e := strconv.ParseInt(id, 10, 64); e != nil || value <= 0 {
				sendError(c, core.Missing, rid)
				return
			}
		}
		r := &request{Context: c, DB: a.DB.WithContext(c.Request.Context()), RID: rid}
		var err error
		if level != "public" {
			raw, _ := c.Cookie("zh_session" + a.Cfg.SessionSuffix)
			if len(c.Request.Header.Values("Authorization")) != 0 {
				r.Actor, err = a.tokenActor(r)
			} else {
				r.Actor, err = a.currentSession(r.DB, raw)
			}
			if err == nil && r.Actor.SSO && !a.identityValid(r.DB, r.Actor.ID, r.Actor.Issuer, time.Time{}) {
				err = core.Fail(401, "企业登录已停用")
			}
			if err == nil && r.Actor.MustChange && level != "session" {
				err = core.Fail(403, "首次登录请先修改密码")
			}
			if err == nil && level != "session" {
				if r.Token == nil {
					err = access.Resolve(r.DB, &r.Actor)
				}
				if err == nil && !access.HasAny(r.Actor, level) {
					err = core.Denied
				}
				if err == nil {
					for _, code := range strings.Split(level, "|") {
						if r.Actor.Can(code) {
							r.Actor.Action = code
							break
						}
					}
					if strings.HasPrefix(c.FullPath(), "/api/sources/:id") && !r.Actor.MayManage(r.ID(), r.Actor.Action) {
						if c.Request.Method != "GET" || !r.Actor.MayManage(r.ID(), "data:metric:view") {
							err = core.Denied
						}
					}
				}
			}
			if err == nil && r.Token == nil && c.Request.Method != "GET" && !hmac.Equal([]byte(c.GetHeader("X-CSRF-Token")), []byte(auth.CSRF(a.Cfg.Key, raw))) {
				err = core.Fail(403, "会话校验已失效，请刷新页面")
			}
		}
		var out any
		if err == nil {
			out, err = f(r)
			if c.Writer.Written() {
				return
			}
		}
		if err == nil && r.Token != nil {
			err = r.tokenFresh(r.DB, false)
		}
		if err == nil && level != "session" && level != "public" && c.Request.Method == "GET" {
			err = store.Fresh(r.DB, r.Actor)
		}
		if err != nil {
			status, _ := core.Public(err)
			if r.Actor.ID > 0 && (status == 403 || status >= 500) {
				outcome := "denied"
				if status >= 500 && !errors.Is(err, gorm.ErrRecordNotFound) {
					outcome = "failed"
				}
				_ = store.Audit(r.DB, r.Actor, c.Request.Method+" "+c.FullPath(), c.Param("id"), outcome, rid)
			}
			sendError(c, err, rid)
			return
		}
		if !c.Writer.Written() {
			c.JSON(200, out)
		}
	}
}
func (a *App) Handler() http.Handler {
	return a.workspaceRouter(a.routes())
}

var ginMode sync.Once

func (a *App) routes() http.Handler {
	ginMode.Do(func() { gin.SetMode(gin.ReleaseMode) })
	g := gin.New()
	if a.spaceID != 0 {
		g.RedirectTrailingSlash = false
	}
	_ = g.SetTrustedProxies(nil)
	g.Use(func(c *gin.Context) {
		rid := config.Random(8)
		c.Set("rid", rid)
		defer func() {
			if recover() != nil {
				slog.Error("request panic", "rid", rid)
				if !c.Writer.Written() {
					sendError(c, errors.New("panic"), rid)
				}
			}
		}()
		c.Header("X-Request-ID", rid)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self'; font-src 'self' data:; img-src 'self' data: blob:; media-src 'self' data: blob:; worker-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if a.Cfg.Secure {
			c.Header("Strict-Transport-Security", "max-age=31536000")
		}
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" {
			if origin := c.GetHeader("Origin"); origin != "" && origin != a.Cfg.PublicURL {
				sendError(c, core.Denied, rid)
				return
			}
			if c.ContentType() != "application/json" {
				sendError(c, core.Fail(415, "仅接受 JSON 请求"), rid)
				return
			}
			size := int64(256 << 10)
			if c.Request.URL.Path == "/api/tool-worker/result" || c.Request.URL.Path == "/api/ai/lab/projects" {
				size = 1 << 20
			}
			if c.Request.URL.Path == "/api/ai/files/preview" || c.Request.URL.Path == "/api/ai/media" || c.Request.URL.Path == "/api/ai/content/images" {
				size = 5 << 20
			}
			if strings.HasPrefix(c.Request.URL.Path, "/api/embedded-chat/") && strings.HasSuffix(c.Request.URL.Path, "/send") {
				size = 5 << 20
			}
			if strings.HasPrefix(c.Request.URL.Path, "/api/ai/agents/") && strings.HasSuffix(c.Request.URL.Path, "/run") {
				size = 17 << 20
			}
			if strings.HasPrefix(c.Request.URL.Path, "/api/ai/skills") {
				size = 11 << 20
			}
			if strings.HasPrefix(c.Request.URL.Path, "/api/ai/agents/") && strings.HasSuffix(c.Request.URL.Path, "/facts/archive") {
				size = 3 << 20
			}
			if c.Request.URL.Path == "/api/knowledge/import" {
				size = 18 << 20
			}
			if c.Request.URL.Path == "/api/knowledge/ocr" {
				size = 3 << 20
			}
			if c.Request.URL.Path == "/api/documents/import-preview" {
				size = 5 << 20
			}
			if strings.HasPrefix(c.Request.URL.Path, "/api/sources") {
				size = 36 << 20
			}
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, size)
		}
		c.Next()
	})
	if a.spaceID == 0 && a.toolWorker != nil {
		g.POST("/api/tool-worker/:op", a.toolWorker.handle)
	}
	g.GET("/livez", func(c *gin.Context) { c.JSON(200, obj{"status": "ok"}) })
	g.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		db, _ := a.DB.DB()
		if !a.ready.Load() || time.Now().Unix()-a.lastTick.Load() > 150 || db.PingContext(ctx) != nil || !a.Rill.Ping(ctx) || !a.catalogReady(ctx) {
			c.JSON(503, obj{"status": "warming"})
			return
		}
		c.JSON(200, obj{"status": "ready"})
	})
	api := g.Group("/api")
	g.GET("/.well-known/agent-card.json", a.wrap("public", a.agentCard))
	api.GET("/a2a/card", a.wrap("public", a.agentCard))
	api.POST("/a2a", a.wrap("public", a.agentRPC))
	for _, x := range []struct {
		verb, path, level string
		f                 endpoint
	}{
		{"GET", "/info", "public", a.info},
		{"POST", "/sso/start", "public", a.ssoStart},
		{"GET", "/sso/callback", "public", a.ssoCallback},
		{"GET", "/sso/callback/:provider", "public", a.ssoCallback},
		{"GET", "/sso/links", "session", a.identityLinks},
		{"POST", "/sso/link/start", "session", a.ssoStart},
		{"POST", "/sso/link/confirm", "session", a.linkIdentity},
		{"POST", "/sso/unlink", "session", a.linkIdentity},
		{"POST", "/login", "public", a.login},
		{"POST", "/logout", "session", a.logout},
		{"GET", "/me", "session", a.me},
		{"POST", "/password", "session", a.password},
		{"POST", "/setup", "session", a.initialize},
		{"GET", "/setup", "system:setting:view", a.setupStatus},
		{"POST", "/setup/probe", "ai:model:test", a.setupProbe},
		{"POST", "/setup/finish", "system:setting:update", a.finishSetup},
		{"GET", "/users", "system:user:view|system:policy:preview|task:task:view|bi:report:view", a.users},
		{"POST", "/users", "system:user:create", a.saveUser},
		{"PUT", "/users/:id", "system:user:update|system:user:grant|system:user:status|system:user:reset", a.saveUser},
		{"GET", "/events", "system:audit:view", a.events},
		{"GET", "/operations", "system:operation:view", a.operations},
		{"GET", "/connections", "data:connection:view", a.connections},
		{"POST", "/connections", "data:connection:create", a.createConnection},
		{"PUT", "/connections/:id", "data:connection:update", a.updateConnection},
		{"GET", "/sources", "bi:query:execute|data:source:view|data:metric:view", a.sources},
		{"POST", "/sources/preview", "data:source:preview", a.preview},
		{"POST", "/sources", "data:source:create", a.addSource},
		{"GET", "/sources/:id", "data:source:view|data:metric:view", a.source},
		{"GET", "/bi/models", "data:metric:security|bi:ask:execute", a.biModels},
		{"POST", "/sources/catalog", "data:source:preview", a.sourceCatalog},
		{"POST", "/sources/:id/understand", "data:metric:security", a.understand},
		{"POST", "/sources/:id/reconcile", "data:metric:security", a.reconcile},
		{"POST", "/sources/:id/relationship", "data:metric:security", a.relationship},
		{"POST", "/sources/:id/publish", "data:metric:publish", a.publish},
		{"POST", "/sources/:id/refresh", "data:source:refresh", a.refresh},
		{"POST", "/sources/:id/rollback", "data:metric:rollback", a.rollback},
		{"PUT", "/sources/:id/draft", "data:metric:draft", a.draft},
		{"PUT", "/sources/:id/freshness", "data:source:schedule", a.setFreshness},
		{"PUT", "/sources/:id/schedule", "data:source:schedule", a.schedule},
		{"GET", "/releases/:id", "data:source:view|data:metric:view", a.release},
		{"POST", "/query", "bi:query:execute", a.query},
		{"POST", "/pivot", "bi:pivot:execute", a.pivot},
		{"POST", "/ask", "bi:ask:execute", a.ask},
		{"GET", "/chats", "bi:ask:execute", a.chats},
		{"GET", "/chats/:id", "bi:ask:execute", a.history},
		{"DELETE", "/chats/:id", "bi:chat:delete", a.deleteChat},
		{"GET", "/cards", "bi:card:view", a.cards},
		{"POST", "/dashboards/design", "bi:card:create", a.designDashboard},
		{"POST", "/dashboards/run", "bi:card:view", a.runDashboard},
		{"POST", "/dashboards/export", "bi:query:export", a.exportDashboard},
		{"GET", "/dashboards", "bi:card:view", a.dashboards},
		{"GET", "/dashboards/:id", "bi:card:view", a.openDashboard},
		{"POST", "/dashboards/:id/analysis", "bi:card:view", interactiveAnalysis(a.analyzeDashboard)},
		{"POST", "/dashboards/:id/analysis/group", "bi:card:view", interactiveAnalysis(a.checkAnalysisGroup)},
		{"POST", "/dashboards/:id/analysis/export", "bi:query:export", interactiveAnalysis(a.exportAnalysis)},
		{"GET", "/monitors", "bi:report:view", a.monitors},
		{"POST", "/monitors/:id/digest", "bi:report:view", interactiveAnalysis(a.monitorDigest)},
		{"POST", "/dashboards/:id/monitors", "bi:report:create|bi:report:update", a.saveMonitor},
		{"POST", "/monitors/:id/control", "bi:report:view", a.controlMonitor},
		{"POST", "/dashboards", "bi:card:create", a.saveDashboard},
		{"PUT", "/dashboards/:id", "bi:card:update", a.saveDashboard},
		{"DELETE", "/dashboards/:id", "bi:card:delete", a.removeDashboard},
		{"POST", "/cards", "bi:card:create", a.pin},
		{"POST", "/cards/:id/top", "bi:card:update", a.changeCard},
		{"DELETE", "/cards/:id", "bi:card:delete", a.changeCard},
		{"GET", "/reports", "bi:report:view", a.reports},
		{"POST", "/reports", "bi:report:create", a.saveReport},
		{"POST", "/reports/compose", "bi:report:create", a.composeReport},
		{"POST", "/reports/compose/export", "bi:query:export", a.exportComposition},
		{"PUT", "/reports/:id", "bi:report:update", a.saveReport},
		{"POST", "/reports/:id/run", "bi:report:run", a.runReport},
		{"GET", "/deliveries", "bi:report:view", a.deliveries},
		{"GET", "/deliveries/:id", "bi:report:view", a.delivery},
		{"POST", "/deliveries/:id/retry", "bi:report:retry", a.retry},
		{"GET", "/tasks", "task:task:view", a.tasks},
		{"POST", "/tasks", "task:task:create", a.createTask},
		{"POST", "/tasks/:id/transition", "task:task:view", a.transition},
		{"GET", "/tasks/:id", "task:task:view", a.task},
		{"POST", "/tasks/:id/query", "task:task:view", a.taskQuery},
		{"POST", "/tasks/:id/analysis", "task:task:view", interactiveAnalysis(a.taskAnalysis)},
		{"GET", "/documents", "knowledge:document:view", a.documents},
		{"POST", "/documents", "knowledge:document:create", a.saveDoc},
		{"PUT", "/documents/:id", "knowledge:document:update", a.saveDoc},
		{"DELETE", "/documents/:id", "knowledge:document:delete", a.deleteDoc},
		{"POST", "/search", "knowledge:document:search", a.search},
	} {
		api.Handle(x.verb, x.path, a.wrap(x.level, x.f))
	}
	if a.spaceID == 0 {
		a.workspaceRoutes(api)
	}
	a.systemRoutes(api)
	a.aiRoutes(api)
	a.flowRoutes(api)
	a.teamRoutes(api)
	a.goalRoutes(api)
	a.planRoutes(api)
	a.mediaRoutes(api)
	a.contentRoutes(api)
	a.developerRoutes(api)
	api.GET("/openapi.json", a.wrap("ai:developer:docs", a.schemaDocument))
	if a.spaceID == 0 {
		g.GET("/swagger-ui.html", a.wrap("ai:developer:docs", a.docsHome))
	}
	a.channelRoutes(api)
	a.embedRoutes(api)
	a.triggerRoutes(api)
	a.libraryRoutes(api)
	spa := ui.Handler()
	if a.spaceID == 0 {
		a.serveEmbed(g, spa)
	}
	g.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			sendError(c, core.Missing, c.GetString("rid"))
			return
		}
		spa.ServeHTTP(c.Writer, c.Request)
	})
	return g
}
func (a *App) Private() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/jwks.json", a.Rill.JWKS)
	mux.HandleFunc("GET /data/{id}/{key}", a.feed)
	mux.HandleFunc("GET /w/{space}/data/{id}/{key}", a.spaceFeed)
	return mux
}
