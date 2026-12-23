package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"zhiheng/internal/config"
)

type layout struct{ bin, icon, desktop, manifest, profiles string }

const product = "zhiheng.intranet.desktop/v1"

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
func (p layout) settings(name string) ([]byte, error) {
	path := filepath.Join(p.profiles, name)
	st, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !st.Mode().IsRegular() || !userOnly(path, st) {
		return nil, fmt.Errorf("请仅允许当前用户读写 %s", name)
	}
	return readLocal(path, 2<<20)
}
func (p layout) localConfig() (config.Config, error) {
	return p.readConfig(config.Desktop)
}

func (p layout) readConfig(parse func([]byte, string) (config.Config, error)) (config.Config, error) {
	data, e := p.settings("local.json")
	if e != nil {
		return config.Config{}, errors.New("请准备仅本人可读的本机配置 local.json")
	}
	projects := filepath.Join(p.profiles, "local-projects")
	cfg, e := parse(data, projects)
	if e != nil {
		return cfg, e
	}
	if e = os.MkdirAll(projects, 0700); e != nil {
		return cfg, e
	}
	for _, dir := range []string{p.profiles, projects} {
		st, e := os.Lstat(dir)
		if e != nil || !st.IsDir() || !userOnly(dir, st) {
			return cfg, errors.New("本机工作目录应为个人独享的普通目录")
		}
	}
	return cfg, nil
}
