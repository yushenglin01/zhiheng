//go:build linux

// Command acpbridge is an optional standalone binary for a separate unprivileged
// agent container. It accepts only framed stdin, never a command or arguments.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"syscall"
	"time"
)

const agentPath = "/opt/zhiheng-agent"

func main() {
	if os.Geteuid() == 0 || len(os.Args) != 2 || !regexp.MustCompile("^[a-z][a-z0-9_]{1,40}$").MatchString(os.Args[1]) {
		log.Fatal("dedicated non-root alias required")
	}
	exe, e := os.Open(agentPath)
	if e != nil {
		log.Fatal("agent unavailable")
	}
	info, e := exe.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Mode()&0111 == 0 {
		log.Fatal("agent is not executable")
	}
	h := sha256.New()
	if _, e = io.Copy(h, exe); e != nil {
		log.Fatal("cannot identify agent")
	}
	_ = exe.Close()
	digest := fmt.Sprintf("%x", h.Sum(nil))
	path := "/run/zhiheng/acp/" + os.Args[1] + ".sock"
	// The IPC directory must be private to this service and the application.
	syscall.Umask(0077)
	if st, e := os.Lstat(path); e == nil {
		if st.Mode()&os.ModeSocket == 0 {
			log.Fatal("invalid endpoint")
		}
		if c, e := net.DialTimeout("unix", path, time.Second); e == nil {
			_ = c.Close()
			log.Fatal("service already active")
		} else if !os.IsNotExist(e) && !isRefused(e) {
			log.Fatal("socket in use")
		}
		if e := os.Remove(path); e != nil {
			log.Fatal("stale endpoint blocked")
		}
	}
	ln, e := net.Listen("unix", path)
	if e != nil {
		log.Fatal("cannot listen on dedicated socket")
	}
	defer ln.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, func() { _ = ln.Close() })
	// One process per connection. No concurrent sharing of an agent session.
	for ctx.Err() == nil {
		conn, e := ln.Accept()
		if e != nil {
			if ctx.Err() != nil {
				return
			}
			log.Fatal("accept failed")
		}
		serve(ctx, conn, digest)
	}
}
func serve(parent context.Context, conn net.Conn, digest string) {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(parent, 48*time.Second)
	defer cancel()
	_ = conn.SetDeadline(time.Now().Add(48 * time.Second))
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	dir, e := os.MkdirTemp("/tmp", "acp-")
	if e != nil {
		return
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, agentPath)
	cmd.Dir = "/workspace"
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "LANG=C.UTF-8", "PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	cmd.Stderr = io.Discard
	stdin, e := cmd.StdinPipe()
	if e != nil {
		return
	}
	defer stdin.Close()
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		return
	}
	defer stdout.Close()
	if cmd.Start() != nil {
		return
	}
	defer func() {
		// Kill only the process group created for this call, before reaping it.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}()
	if _, e := fmt.Fprintf(conn, "zhiheng.acp.v1 %s\n", digest); e != nil {
		return
	}
	go func() { _, _ = io.Copy(stdin, io.LimitReader(conn, 2<<20)); _ = stdin.Close(); cancel() }()
	_, _ = io.Copy(conn, io.LimitReader(stdout, 2<<20))
}
func isRefused(err error) bool { return errors.Is(err, syscall.ECONNREFUSED) }
