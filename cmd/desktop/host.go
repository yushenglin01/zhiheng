package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/desktoprelease"
	"zhiheng/internal/netpolicy"
	"zhiheng/internal/runtimeapp"
)

// The GUI consumes a bounded JSON handshake on stdout. Keep database
// diagnostics and configuration values out of the UI and error messages.
type hostReply struct {
	BuildRevision string `json:"buildRevision,omitempty"`
	PublicNetwork bool   `json:"publicNetwork,omitempty"`
	Origin        string `json:"origin,omitempty"`
	Version       string `json:"version,omitempty"`
	Path          string `json:"path,omitempty"`
}

func hostCommand(ctx context.Context, args []string, input io.Reader, output io.Writer) error {
	enc := json.NewEncoder(output)
	if len(args) == 1 && args[0] == "--version" {
		return enc.Encode(hostReply{Version: desktoprelease.Version, BuildRevision: config.BuildRevision()})
	}
	if len(args) != 2 {
		return errors.New("请使用知衡桌面客户端启动")
	}
	if args[0] == "probe" {
		timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		result, err := probePlatform(timeout, args[1])
		if err != nil {
			return err
		}
		return enc.Encode(result)
	}
	if !filepath.IsAbs(args[1]) || filepath.Clean(args[1]) != args[1] {
		return errors.New("请检查个人配置目录")
	}
	p := layout{profiles: args[1]}
	st, err := os.Lstat(p.profiles)
	if err != nil || !st.IsDir() || !userOnly(p.profiles, st) {
		return errors.New("请限制个人配置目录的访问权限")
	}
	switch {
	case args[0] == "serve":
		cfg, err := p.readConfig(config.NativeDesktop)
		if err != nil {
			return err
		}
		return serveHost(ctx, cfg, input, enc)
	case args[0] == "check-updates", args[0] == "auto-check", strings.HasPrefix(args[0], "download-update:") && versionParts(strings.TrimPrefix(args[0], "download-update:")) != nil:
		result, err := p.nativeUpdate(ctx, args[0])
		if err != nil {
			return err
		}
		return enc.Encode(result)
	}
	return errors.New("未知的桌面操作")
}

func probePlatform(ctx context.Context, origin string) (hostReply, error) {
	public, err := platformNetwork(ctx, origin)
	if err != nil {
		return hostReply{}, err
	}
	return probeAt(ctx, origin, public)
}

func probeAt(ctx context.Context, origin string, public bool) (hostReply, error) {
	newClient := netpolicy.Client
	if public {
		newClient = netpolicy.PlatformClient
	}
	c := newClient(8 * time.Second)
	defer c.CloseIdleConnections()
	return readPlatform(ctx, origin, public, c)
}

func readPlatform(ctx context.Context, origin string, public bool, c *http.Client) (hostReply, error) {
	read := func(path string, result any) bool {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
		if err != nil {
			return false
		}
		res, err := c.Do(req)
		if err != nil {
			return false
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 65537))
		return err == nil && res.StatusCode == 200 && len(b) <= 65536 && json.Unmarshal(b, result) == nil
	}
	var health struct{ Status string }
	var info struct {
		Version       string
		PublicNetwork bool
		Ready         bool
		Demo          *bool
		HasSession    *bool
	}
	if !read("/readyz", &health) || health.Status != "ready" {
		return hostReply{}, errors.New("服务尚未就绪，请检查地址、网络连接和证书后重试")
	}
	if !read("/api/info", &info) || versionParts(info.Version) == nil || !info.Ready || info.Demo == nil || info.HasSession == nil {
		return hostReply{}, errors.New("无法确认知衡服务，请填写平台根地址")
	}
	if public && (!info.PublicNetwork || *info.Demo || !strings.HasPrefix(origin, "https://")) {
		return hostReply{}, errors.New("服务端未开启生产环境公网访问")
	}
	return hostReply{Origin: origin, Version: info.Version, PublicNetwork: public}, nil
}

func serveHost(parent context.Context, cfg config.Config, input io.Reader, enc *json.Encoder) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	// A closed pipe also handles crashes of the parent process on Windows.
	go func() { var b [1]byte; _, _ = input.Read(b[:]); cancel() }()
	done := make(chan error, 1)
	bound := make(chan string, 1)
	go func() { done <- runtimeapp.ServeDesktop(ctx, cfg, bound) }()
	timeout, stop := context.WithTimeout(ctx, 55*time.Second)
	defer stop()
	failed := errors.New("本机服务未能启动，请检查端口和专用 PostgreSQL 数据库")
	select {
	case <-done:
		return failed
	case <-timeout.Done():
		cancel()
		<-done
		return failed
	case cfg.PublicURL = <-bound:
	}
	for {
		reply, err := probePlatform(timeout, cfg.PublicURL)
		if err == nil {
			if enc.Encode(reply) != nil {
				cancel()
			}
			if err = <-done; err != nil {
				return errors.New("本机服务意外停止，请重新连接")
			}
			return nil
		}
		select {
		case <-done:
			return failed
		case <-timeout.Done():
			cancel()
			<-done
			return errors.New("本机服务等待超时，请检查 Rill 和工作目录")
		case <-time.After(500 * time.Millisecond):
		}
	}
}
