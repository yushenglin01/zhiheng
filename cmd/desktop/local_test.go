//go:build !windows

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"zhiheng/internal/config"
)

func TestLocalBoundary(t *testing.T) {
	p := isolated(t)
	if e := os.MkdirAll(p.profiles, 0700); e != nil {
		t.Fatal(e)
	}
	profile := config.DesktopProfile{PublicPort: 18771, PrivatePort: 18772, DatabasePort: 15432, RuntimePort: 18773, AdminPassword: "desktop-only-pass", DatabasePassword: "database-password", Secret: config.Random(32)}
	data, _ := json.Marshal(profile)
	name := filepath.Join(p.profiles, "local.json")
	if e := os.WriteFile(name, data, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := p.localConfig(); e == nil {
		t.Fatal("accepted shared file")
	}
	if e := os.Chmod(name, 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("ZH_DATABASE_URL", "postgres://unrelated")
	cfg, e := p.localConfig()
	if e != nil || cfg.Demo || cfg.Addr != "127.0.0.1:18771" || cfg.PublicURL != "http://127.0.0.1:18771" || !strings.Contains(cfg.DB, "@127.0.0.1:15432/zhiheng_desktop?") || cfg.SessionSuffix != "_desktop" {
		t.Fatal(e)
	}
	for _, v := range browserEnvironment() {
		if strings.HasPrefix(v, "ZH_") {
			t.Fatal("provider credentials leaked to browser")
		}
	}
	if p.setMode("override") == nil {
		t.Fatal("invalid mode")
	}
	if v, _ := p.mode(""); v != "remote" {
		t.Fatal(v)
	}
	profile.DatabasePort = profile.PublicPort
	data, _ = json.Marshal(profile)
	if _, e = config.Desktop(data, p.profiles); e == nil {
		t.Fatal("port conflict")
	}
	if _, e = config.Desktop([]byte(`{"databaseURL":"postgres://unrelated"}`), p.profiles); e == nil {
		t.Fatal("unsolicited db")
	}
}

func TestUpdateTrust(t *testing.T) {
	p := isolated(t)
	if e := p.install("https://office.internal", []byte("prior")); e != nil {
		t.Fatal(e)
	}
	key, priv, _ := ed25519.GenerateKey(rand.Reader)
	data := []byte("not a Linux executable")
	exe := os.Getenv("ZH_QA_DESKTOP")
	if exe != "" {
		var e error
		data, e = os.ReadFile(exe)
		if e != nil {
			t.Fatal(e)
		}
	}
	m := updateManifest{Version: "1.99.7", Size: int64(len(data)), SHA256: digest(data)}
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.message()))
	pub := base64.StdEncoding.EncodeToString(key)
	for _, value := range []string{"", "1.3", "1.2.3/../payload", "1.0.01", "v1.5.0"} {
		if versionParts(value) != nil {
			t.Fatal(value)
		}
	}
	altered := m
	altered.SHA256 = digest([]byte("modified"))
	if altered.verify(pub) || m.verify("") || !m.verify(pub) {
		t.Fatal("signature verification")
	}
	testServer := func(payload []byte) *httptest.Server {
		return httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/desktop/linux-amd64/release.json":
				json.NewEncoder(w).Encode(m)
			case "/desktop/linux-amd64/1.99.7/zhiheng-desktop":
				w.Write(payload)
			default:
				http.NotFound(w, r)
			}
		}))
	}
	bad := testServer([]byte("corrupt"))
	defer bad.Close()
	policy := updatePolicy{Origin: bad.URL, PublicKey: pub, Automatic: true}
	if v, e := p.checkUpdate(t.Context(), bad.Client(), policy, false); e != nil || v != m.Version {
		t.Fatal(e, v)
	}
	if _, e := p.checkUpdate(t.Context(), bad.Client(), policy, true); e == nil {
		t.Fatal("corrupt download")
	}
	if b, e := os.ReadFile(p.bin); e != nil || string(b) != "prior" {
		t.Fatal("prior install lost")
	}
	good := testServer(data)
	defer good.Close()
	policy.Origin = good.URL
	v, e := p.checkUpdate(t.Context(), good.Client(), policy, true)
	if exe == "" {
		if e == nil {
			t.Fatal("accepted non-ELF")
		}
		return
	}
	if e != nil || v != m.Version {
		t.Fatal(e, v)
	}
	now, e := p.verified()
	if e != nil || now.Version != v || now.Origin != "https://office.internal" {
		t.Fatal("update did not preserve origin", e)
	}
	if next, e := p.checkUpdate(t.Context(), good.Client(), policy, true); e != nil || next != "" {
		t.Fatal("version replay")
	}
}
func unusedPort(t *testing.T) int {
	t.Helper()
	s, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	return s.Addr().(*net.TCPAddr).Port
}

// Executed in the networking-disabled, temporary PostgreSQL container only.
func TestDesktopLocalWithPostgres(t *testing.T) {
	exe := os.Getenv("ZH_QA_DESKTOP")
	if exe == "" {
		t.Skip("requires isolated desktop-test")
	}
	p := isolated(t)
	tmp := t.TempDir()
	runner := func(name string, args ...string) string {
		t.Helper()
		b, e := exec.CommandContext(t.Context(), name, args...).CombinedOutput()
		if e != nil {
			t.Fatal(name, e, string(b))
		}
		return string(b)
	}
	if e := os.MkdirAll(p.profiles, 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(tmp, "chromium"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\nsleep 4\n"), 0700); e != nil {
		t.Fatal(e)
	}
	t.Setenv("PATH", tmp+":"+os.Getenv("PATH"))
	t.Setenv("PGUSER", "postgres")
	t.Setenv("PGHOST", "127.0.0.1")
	dbPort := unusedPort(t)
	t.Setenv("PGPORT", strconv.Itoa(dbPort))
	pg := filepath.Join(tmp, "db")
	runner("initdb", "-U", "postgres", "-D", pg, "-A", "trust", "--locale=C", "-E", "UTF8")
	runner("pg_ctl", "-D", pg, "-l", filepath.Join(tmp, "server.log"), "-o", fmt.Sprintf("-k %s -p %d -h 127.0.0.1 -c shared_buffers=16MB", tmp, dbPort), "-w", "start")
	defer runner("pg_ctl", "-D", pg, "-m", "fast", "-w", "stop")
	runner("psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", "postgres", "-c", "CREATE ROLE zhiheng_desktop LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE")
	runner("psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", "postgres", "-c", "CREATE DATABASE zhiheng_desktop OWNER zhiheng_desktop")
	engine := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/ping" || r.Header.Get("Authorization") == "" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte("{}"))
	}))
	defer engine.Close()
	port, _ := strconv.Atoi(strings.Split(engine.URL, ":")[2])
	cfg := config.DesktopProfile{PublicPort: unusedPort(t), PrivatePort: unusedPort(t), DatabasePort: dbPort, RuntimePort: port, AdminPassword: "unique-desktop-admin", DatabasePassword: "unique-desktop-db", Secret: config.Random(32)}
	data, _ := json.Marshal(cfg)
	if e := os.WriteFile(filepath.Join(p.profiles, "local.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer remote.Close()
	runner(exe, "--install", remote.URL)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.bin, "--mode", "local", "--page", "ask")
	done := make(chan error, 1)
	var out strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &out
	if e := cmd.Start(); e != nil {
		t.Fatal(e)
	}
	go func() { done <- cmd.Wait() }()
	origin := fmt.Sprintf("http://127.0.0.1:%d", cfg.PublicPort)
	for check(ctx, origin) != nil {
		select {
		case e := <-done:
			t.Fatal("desktop startup", e, out.String())
		case <-ctx.Done():
			t.Fatal("desktop timed out")
		case <-time.After(100 * time.Millisecond):
		}
	}
	req, _ := http.NewRequest("GET", origin+"/api/info", nil)
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	var info struct {
		Demo    bool
		Version string
	}
	if json.NewDecoder(res.Body).Decode(&info) != nil || res.StatusCode != 200 || info.Demo {
		t.Fatal("platform not running")
	}
	res.Body.Close()
	req.Host = "foreign.internal"
	res, e = http.DefaultClient.Do(req)
	if e != nil || res.StatusCode != 421 {
		t.Fatal("invalid Host accepted")
	}
	res.Body.Close()
	if e = <-done; e != nil || !strings.Contains(out.String(), "--app="+origin+"/ask") {
		t.Fatal(e, out.String())
	}
	if mode, e := p.mode(""); e != nil || mode != "local" {
		t.Fatal("local mode not retained")
	}
	if check(ctx, origin) == nil {
		t.Fatal("leaked listener")
	}
	if strings.TrimSpace(runner("psql", "-AtX", "-d", "zhiheng_desktop", "-c", "SELECT count(*) FROM users WHERE login='admin'")) != "1" {
		t.Fatal("local admin missing")
	}
	// Run the GUI host handshake against the same disposable, now idle DB.
	cfg.PublicPort = 0
	data, _ = json.Marshal(cfg)
	if e = os.WriteFile(filepath.Join(p.profiles, "local.json"), data, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = p.localConfig(); e == nil {
		t.Fatal("Linux launcher needs an explicit public port")
	}
	in, control := io.Pipe()
	reply, handshake := io.Pipe()
	defer control.Close()
	defer reply.Close()
	exit := make(chan error, 1)
	go func() {
		hostErr := hostCommand(ctx, []string{"serve", p.profiles}, in, handshake)
		_ = handshake.CloseWithError(hostErr)
		exit <- hostErr
	}()
	var ready hostReply
	if e = json.NewDecoder(reply).Decode(&ready); e != nil || !strings.HasPrefix(ready.Origin, "http://127.0.0.1:") || ready.Version != config.Version {
		t.Fatal("desktop host handshake failed", ready, e)
	}
	if _, e = probePlatform(ctx, ready.Origin); e != nil {
		t.Fatal(e)
	}
	_ = control.Close()
	select {
	case e = <-exit:
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal("desktop host did not release the service")
	}
	if check(ctx, ready.Origin) == nil {
		t.Fatal("orphaned local service after parent EOF")
	}
	runner(p.bin, "--mode", "remote", "--check")
	if mode, e := p.mode(""); e != nil || mode != "remote" {
		t.Fatal("remote mode not retained")
	}
}
