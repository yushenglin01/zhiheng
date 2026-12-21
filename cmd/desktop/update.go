package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"debug/buildinfo"
	"debug/elf"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"zhiheng/internal/config"
	"zhiheng/internal/netpolicy"
)

type updatePolicy struct {
	Origin    string `json:"origin"`
	PublicKey string `json:"publicKey"`
	Automatic bool   `json:"automatic"`
}
type updateManifest struct {
	Version   string `json:"version"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

var invalidUpdate = errors.New("无法验证内网更新，继续保留原安装")

func versionParts(raw string) []int {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil
	}
	out := make([]int, 3)
	for i, part := range parts {
		n, e := strconv.ParseUint(part, 10, 24)
		if e != nil || strconv.FormatUint(n, 10) != part {
			return nil
		}
		out[i] = int(n)
	}
	return out
}
func validDocument(raw []byte, value any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return json.Valid(raw) && d.Decode(value) == nil
}
func (m updateManifest) message() []byte {
	return []byte(fmt.Sprintf("%s\nlinux/amd64\n%s\n%d\n%s\n", product, m.Version, m.Size, m.SHA256))
}
func (m updateManifest) verify(public string) bool {
	sig, e := base64.StdEncoding.DecodeString(m.Signature)
	if e != nil {
		return false
	}
	key, e := base64.StdEncoding.DecodeString(public)
	if e != nil || len(key) != ed25519.PublicKeySize || m.Size <= 0 || m.Size > 64<<20 || versionParts(m.Version) == nil {
		return false
	}
	sum, e := hex.DecodeString(m.SHA256)
	return e == nil && len(sum) == 32 && ed25519.Verify(key, m.message(), sig)
}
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
func fetchUpdate(ctx context.Context, c *http.Client, url string, max int64) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return nil, invalidUpdate
	}
	res, e := c.Do(req)
	if e != nil {
		return nil, invalidUpdate
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > max {
		return nil, invalidUpdate
	}
	raw, e := io.ReadAll(io.LimitReader(res.Body, max+1))
	if e != nil || int64(len(raw)) > max {
		return nil, invalidUpdate
	}
	return raw, nil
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
	current := versionParts(config.Version)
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
