// Package runtimeapp starts the same platform for Compose and an explicitly
// selected local desktop. Bind both ports before opening or migrating a DB.
package runtimeapp

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"time"
	"zhiheng/internal/auth"
	"zhiheng/internal/config"
	"zhiheng/internal/rill"
	"zhiheng/internal/server"
	"zhiheng/internal/store"
)

func Serve(parent context.Context, cfg config.Config, bound chan<- struct{}) error {
	return serve(parent, cfg, bound, nil)
}

// ServeDesktop reports the actual bound URL only after both HTTP servers
// have started. Binding :0 once avoids racing another process for a free port.
func ServeDesktop(parent context.Context, cfg config.Config, started chan<- string) error {
	return serve(parent, cfg, nil, started)
}

func serve(parent context.Context, cfg config.Config, bound chan<- struct{}, started chan<- string) error {
	ctx, stop := context.WithCancel(parent)
	defer stop()
	publicListener, e := net.Listen("tcp", cfg.Addr)
	if e != nil {
		return e
	}
	defer publicListener.Close()
	if started != nil {
		cfg.Addr = publicListener.Addr().String()
		cfg.PublicURL = "http://" + cfg.Addr
	}
	privateListener, e := net.Listen("tcp", cfg.PrivateAddr)
	if e != nil {
		return e
	}
	defer privateListener.Close()
	db, e := store.Open(ctx, cfg.DB)
	if e != nil {
		return e
	}
	raw, _ := db.DB()
	defer raw.Close()
	key, e := auth.Init(ctx, db, cfg)
	if e != nil {
		return e
	}
	app := server.New(db, cfg, rill.New(cfg, key))
	if e = app.Seed(ctx); e != nil {
		return e
	}
	errs := make(chan error, 2)
	run := func(l net.Listener, addr string, h http.Handler) *http.Server {
		if bound != nil || started != nil {
			h = hostOnly(addr, h)
		}
		s := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 8 * time.Second, ReadTimeout: 55 * time.Second, WriteTimeout: 95 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 16}
		go func() { errs <- s.Serve(l) }()
		return s
	}
	private := run(privateListener, cfg.PrivateAddr, app.Private())
	public := run(publicListener, cfg.Addr, networkHandler(cfg, app.Handler()))
	done := make(chan struct{})
	go func() { defer close(done); app.Work(ctx) }()
	if bound != nil {
		close(bound)
	}
	if started != nil {
		select {
		case started <- cfg.PublicURL:
		case <-ctx.Done():
		}
	}
	slog.Info("ZhiHeng online", "version", config.Version, "demo", cfg.Demo, "publicNetwork", cfg.PublicNetwork)
	select {
	case <-ctx.Done():
	case e = <-errs:
		stop()
	}
	grace, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	_ = public.Shutdown(grace)
	_ = private.Shutdown(grace)
	select {
	case <-done:
	case <-grace.Done():
	}
	return e
}

func hostOnly(host string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "invalid desktop host", http.StatusMisdirectedRequest)
			return
		}
		h.ServeHTTP(w, r)
	})
}
