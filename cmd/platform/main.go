package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/extensions"
	"zhiheng/internal/netpolicy"
	"zhiheng/internal/runtimeapp"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp-stdio", "extension-stdio":
			if len(os.Args) != 4 || extensions.Stdio(os.Args[2], os.Args[3]) != nil {
				os.Exit(1)
			}
			return
		case "health":
			path := "/livez"
			if len(os.Args) > 2 && os.Args[2] == "ready" {
				path = "/readyz"
			}
			c := http.Client{Timeout: 4 * time.Second}
			resp, e := c.Get("http://127.0.0.1:8080" + path)
			if e != nil || resp.StatusCode != 200 {
				os.Exit(1)
			}
			resp.Body.Close()
			return
		case "version":
			fmt.Println(config.Version)
			return
		default:
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		slog.Error("startup failed", "reason", err.Error())
		os.Exit(1)
	}
}
func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg, e := config.Load()
	if e != nil {
		return e
	}
	if cfg.PublicNetwork {
		netpolicy.EnablePublicServices()
	}
	return runtimeapp.Serve(ctx, cfg, nil)
}
