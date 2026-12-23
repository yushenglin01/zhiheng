//go:build !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"zhiheng/internal/runtimeapp"
)

func (p layout) mode(selected string) (string, error) {
	if selected == "" {
		raw, e := p.settings("mode")
		if errors.Is(e, os.ErrNotExist) {
			return "remote", nil
		}
		if e != nil {
			return "", e
		}
		selected = strings.TrimSpace(string(raw))
	}
	if selected != "remote" && selected != "local" {
		return "", errors.New("请选择 --mode local 或 --mode remote")
	}
	return selected, nil
}
func (p layout) setMode(name string) error {
	if name == "" {
		return nil
	}
	if _, e := p.mode(name); e != nil {
		return e
	}
	return replace(filepath.Join(p.profiles, "mode"), []byte(name+"\n"), 0600)
}
func browserEnvironment() []string {
	var out []string
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "ZH_") && !strings.HasPrefix(item, "PGPASSWORD=") {
			out = append(out, item)
		}
	}
	return out
}
func (p layout) runLocal(browser, page, selected string, verify bool) error {
	cfg, e := p.localConfig()
	if e != nil {
		return e
	}
	args, e := p.arguments(cfg.PublicURL, page)
	if e != nil {
		return e
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 55*time.Second)
	defer cancel()
	bound := make(chan struct{})
	done := make(chan struct{})
	var result error
	go func() { defer close(done); result = runtimeapp.Serve(ctx, cfg, bound) }()
	defer func() { stop(); <-done }()
	select {
	case <-done:
		return result
	case <-startup.Done():
		return errors.New("本机服务启动超时，请检查独立 PostgreSQL")
	case <-bound:
	}
	for check(startup, cfg.PublicURL) != nil {
		select {
		case <-done:
			return result
		case <-startup.Done():
			return errors.New("请检查本地 Rill 引擎、证书和工作目录")
		case <-time.After(450 * time.Millisecond):
		}
	}
	if e = p.setMode(selected); e != nil {
		return e
	}
	if verify {
		fmt.Println("本机后端、数据库和 Rill 已就绪。")
		return nil
	}
	cmd := exec.CommandContext(ctx, browser, args...)
	cmd.Env = browserEnvironment()
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if e = cmd.Start(); e != nil {
		return e
	}
	closing := make(chan error, 1)
	go func() { closing <- cmd.Wait() }()
	select {
	case <-done:
		stop()
		<-closing
		return result
	case e := <-closing:
		return e
	}
}
