//go:build !windows

package main

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"debug/elf"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"zhiheng/internal/desktoprelease"
	"zhiheng/internal/netpolicy"
)

func (m updateManifest) matches(b []byte) bool {
	if int64(len(b)) != m.Size || digest(b) != m.SHA256 {
		return false
	}
	file, e := elf.NewFile(bytes.NewReader(b))
	if e != nil || file.Machine != elf.EM_X86_64 || file.Class != elf.ELFCLASS64 || file.Type != elf.ET_EXEC && file.Type != elf.ET_DYN {
		return false
	}
	info, e := buildinfo.Read(bytes.NewReader(b))
	if e != nil || info.Path != "zhiheng/cmd/desktop" {
		return false
	}
	settings := map[string]string{}
	for _, setting := range info.Settings {
		settings[setting.Key] = setting.Value
	}
	return settings["GOOS"] == "linux" && settings["GOARCH"] == "amd64"
}
func (p layout) checkUpdate(ctx context.Context, c *http.Client, policy updatePolicy, apply bool) (string, error) {
	if !strings.HasPrefix(policy.Origin, "https://") || private(ctx, policy.Origin) != nil {
		return "", invalidUpdate
	}
	base := policy.Origin + "/desktop/linux-amd64/"
	raw, e := fetchUpdate(ctx, c, base+"release.json", 4096)
	var m updateManifest
	if e != nil || !validDocument(raw, &m) || !m.verify(policy.PublicKey) {
		return "", invalidUpdate
	}
	f, e := os.Open(filepath.Dir(p.manifest))
	if e != nil {
		return "", e
	}
	defer f.Close()
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		return "", errors.New("已有安装任务，请稍后重试")
	}
	install, e := p.verified()
	if e != nil {
		return "", e
	}
	current := versionParts(desktoprelease.Version)
	if v := versionParts(install.Version); slices.Compare(v, current) > 0 {
		current = v
	}
	if slices.Compare(versionParts(m.Version), current) <= 0 {
		return "", nil
	}
	if !apply {
		return m.Version, nil
	}
	b, e := fetchUpdate(ctx, c, base+m.Version+"/zhiheng-desktop", m.Size)
	if e != nil || !m.matches(b) {
		return "", invalidUpdate
	}
	latest, e := p.verified()
	if e != nil || latest != install {
		return "", invalidUpdate
	}
	if e = p.installVersion(install.Origin, b, m.Version); e != nil {
		return "", e
	}
	return m.Version, nil
}
func (p layout) update(check, apply bool) error {
	b, e := p.settings("updates.json")
	if errors.Is(e, os.ErrNotExist) && !check && !apply {
		return nil
	}
	if e != nil {
		return e
	}
	var policy updatePolicy
	if !validDocument(b, &policy) {
		return invalidUpdate
	}
	if !policy.Automatic && !check && !apply {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	version, e := p.checkUpdate(ctx, netpolicy.Client(30*time.Second), policy, !check)
	if e != nil {
		return e
	}
	if version == "" {
		if check || apply {
			fmt.Println("未发现更新版本。")
		}
	} else if check {
		fmt.Println("可更新至", version)
	} else {
		fmt.Println("已校验并安装版本", version, "，下一次启动生效。")
	}
	return nil
}
