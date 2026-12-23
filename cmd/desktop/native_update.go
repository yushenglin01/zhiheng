package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/desktoprelease"
	"zhiheng/internal/netpolicy"
)

// Native clients never install files silently. The OS installer is offered
// only after a second verification of the selected signed release.
func (p layout) nativeUpdate(ctx context.Context, action string) (hostReply, error) {
	data, err := p.settings("updates.json")
	if errors.Is(err, os.ErrNotExist) {
		if action == "auto-check" {
			return hostReply{}, nil
		}
		return hostReply{}, errors.New("尚未设置内网更新源，请联系管理员配置 updates.json")
	}
	var policy updatePolicy
	if err != nil || !validDocument(data, &policy) {
		return hostReply{}, invalidUpdate
	}
	if action == "auto-check" && !policy.Automatic {
		return hostReply{}, nil
	}
	timeout, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	client := netpolicy.Client(4 * time.Minute)
	defer client.CloseIdleConnections()
	return p.getInstaller(timeout, client, policy, runtime.GOOS+"/"+runtime.GOARCH, strings.TrimPrefix(action, "download-update:"))
}
func (p layout) getInstaller(ctx context.Context, c *http.Client, policy updatePolicy, target, action string) (hostReply, error) {
	name := desktoprelease.Installer(target)
	probe, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if name == "" || !strings.HasPrefix(policy.Origin, "https://") || private(probe, policy.Origin) != nil {
		return hostReply{}, invalidUpdate
	}
	base := policy.Origin + "/desktop/" + strings.ReplaceAll(target, "/", "-") + "/"
	raw, err := fetchUpdate(probe, c, base+"release.json", 4096)
	var m updateManifest
	if err != nil || !validDocument(raw, &m) || !m.verifyFor(policy.PublicKey, target, desktoprelease.MaxSize) {
		return hostReply{}, invalidUpdate
	}
	if slices.Compare(versionParts(m.Version), versionParts(config.Version)) <= 0 {
		return hostReply{}, nil
	}
	if action == "check-updates" || action == "auto-check" {
		return hostReply{Version: m.Version}, nil
	}
	if action != m.Version {
		return hostReply{}, invalidUpdate
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+m.Version+"/"+name, nil)
	if err != nil {
		return hostReply{}, invalidUpdate
	}
	res, err := c.Do(req)
	if err != nil {
		return hostReply{}, invalidUpdate
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || (res.ContentLength >= 0 && res.ContentLength != m.Size) {
		return hostReply{}, invalidUpdate
	}
	dir, err := os.MkdirTemp(p.profiles, "update-")
	if err != nil {
		return hostReply{}, invalidUpdate
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return hostReply{}, invalidUpdate
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), io.LimitReader(res.Body, m.Size+1))
	valid := err == nil && n == m.Size && fmt.Sprintf("%x", hash.Sum(nil)) == m.SHA256 && desktoprelease.Valid(target, f, n) && f.Sync() == nil
	if f.Close() != nil || !valid {
		return hostReply{}, invalidUpdate
	}
	keep = true
	return hostReply{Version: m.Version, Path: path}, nil
}
