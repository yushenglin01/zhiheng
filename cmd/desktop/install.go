package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"zhiheng/internal/config"
)

const icon = `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40" viewBox="0 0 40 40" fill="none">
<title>知衡</title><path d="M2 12 9 3h28l-7 9H2Z" fill="#5154E6"/>
<path d="m14 15 11-1h7L15 37H3l16-22Z" fill="#4444CB"/>
<path d="m10 28 12-16h8L18 28Z" fill="#8387FF"/>
<path d="M3 37l7-9h28l-7 9H3Z" fill="#5559EC"/>
<circle cx="33" cy="20" r="4" fill="#25B9B1"/></svg>`

type layout struct{ bin, icon, desktop, manifest, profiles string }
type receipt struct {
	Product string    `json:"product"`
	Version string    `json:"version,omitempty"`
	Origin  string    `json:"origin"`
	Hashes  [3]string `json:"hashes"`
}

const product = "zhiheng.intranet.desktop/v1"

func directories() (layout, error) {
	home, e := os.UserHomeDir()
	if e != nil {
		return layout{}, e
	}
	data, state := os.Getenv("XDG_DATA_HOME"), os.Getenv("XDG_STATE_HOME")
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	for _, dir := range []string{data, state} {
		if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir || strings.ContainsAny(dir, "\x00\r\n\t\\\"%$\x60=") {
			return layout{}, errors.New("请使用常规的绝对路径作为 XDG 目录")
		}
	}
	app := filepath.Join(data, "zhiheng-desktop")
	return layout{filepath.Join(app, "zhiheng-desktop"), filepath.Join(app, "mark.svg"), filepath.Join(data, "applications", "com.zhiheng.Desktop.desktop"), filepath.Join(app, "installation.json"), filepath.Join(state, "zhiheng-desktop")}, nil
}
func (p layout) targets() [3]string { return [3]string{p.bin, p.icon, p.desktop} }
func (p layout) entry() string {
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Version=1.0
Name=知衡
Name[en]=ZhiHeng
Comment=内网数据工作台
Exec="%s"
Icon=%s
Terminal=false
Categories=Office;Database;
StartupNotify=false
Actions=Ask;Agents;

[Desktop Action Ask]
Name=智能问数
Exec="%s" --page ask

[Desktop Action Agents]
Name=数字员工
Exec="%s" --page agents
`, p.bin, p.icon, p.bin, p.bin)
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func readLocal(name string, max int64) ([]byte, error) {
	st, e := os.Lstat(name)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || st.Size() > max {
		return nil, errors.New("目标不是有效的知衡文件")
	}
	return os.ReadFile(name)
}
func (p layout) installed() (receipt, error) {
	var m receipt
	b, e := readLocal(p.manifest, 4096)
	if e != nil {
		return m, e
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if !json.Valid(b) || d.Decode(&m) != nil || m.Product != product || !validOrigin(m.Origin) {
		return m, errors.New("桌面安装记录无效")
	}
	return m, nil
}
func (p layout) verified() (receipt, error) {
	m, e := p.installed()
	if e != nil {
		return m, e
	}
	for i, name := range p.targets() {
		b, e := readLocal(name, 64<<20)
		if e != nil || m.Hashes[i] != digest(b) {
			return m, fmt.Errorf("已有文件被修改，请保留并核对 %s", name)
		}
	}
	return m, nil
}
func replace(name string, b []byte, mode os.FileMode) error {
	parent := filepath.Dir(name)
	if e := os.MkdirAll(parent, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(parent, ".zh-install-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e == nil {
		e = f.Chmod(mode)
	}
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), name)
}
func (p layout) install(origin string, binary []byte) error {
	return p.installVersion(origin, binary, config.Version)
}
func (p layout) installVersion(origin string, binary []byte, version string) error {
	if !validOrigin(origin) || len(binary) == 0 {
		return errors.New("请输入内网 HTTPS 平台根地址，本机回环可使用 HTTP")
	}
	_, e := p.verified()
	first := errors.Is(e, os.ErrNotExist)
	if e != nil && !first {
		return e
	}
	files := p.targets()
	if first {
		for _, name := range files {
			if _, e := os.Lstat(name); !errors.Is(e, os.ErrNotExist) {
				return fmt.Errorf("拒绝覆盖已有文件 %s", name)
			}
		}
	}
	contents := [4][]byte{binary, []byte(icon), []byte(p.entry())}
	m := receipt{Product: product, Origin: origin, Version: version}
	for i := range files {
		m.Hashes[i] = digest(contents[i])
	}
	contents[3], e = json.MarshalIndent(m, "", "  ")
	if e != nil {
		return e
	}
	mode := [4]os.FileMode{0700, 0600, 0644, 0600}
	var prior [4][]byte
	names := append(files[:], p.manifest)
	if !first {
		for i, name := range names {
			if prior[i], e = readLocal(name, 64<<20); e != nil {
				return e
			}
		}
	}
	for i, name := range names {
		if e := replace(name, contents[i], mode[i]); e != nil {
			for j := i - 1; j >= 0; j-- {
				if first {
					e = errors.Join(e, os.Remove(names[j]))
				} else {
					e = errors.Join(e, replace(names[j], prior[j], mode[j]))
				}
			}
			return e
		}
	}
	return nil
}
func (p layout) uninstall() error {
	if _, e := p.verified(); e != nil {
		return e
	}
	for _, name := range []string{p.desktop, p.icon, p.bin, p.manifest} {
		if e := os.Remove(name); e != nil {
			return e
		}
	}
	return nil
}
