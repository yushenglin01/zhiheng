//go:build !windows

// Command desktop installs a per-user Linux application for an internal
// deployment. The organization's current Chromium provides the application
// window and OS certificate store. No general-purpose shell is started.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"zhiheng/internal/config"
)

func browser() (string, error) {
	for _, name := range []string{"chromium", "chromium-browser", "google-chrome-stable", "google-chrome", "microsoft-edge-stable"} {
		p, e := exec.LookPath(name)
		if e == nil && filepath.IsAbs(p) {
			return p, nil
		}
	}
	return "", errors.New("请由管理员安装 Chromium、Chrome 或 Edge")
}
func (p layout) arguments(origin, page string) ([]string, error) {
	paths := map[string]string{"home": "/", "ask": "/ask", "agents": "/agents"}
	path, ok := paths[page]
	if !ok || !validOrigin(origin) {
		return nil, errors.New("无效的入口")
	}
	profile := filepath.Join(p.profiles, digest([]byte(origin))[:24])
	if e := os.MkdirAll(profile, 0700); e != nil {
		return nil, e
	}
	st, e := os.Lstat(profile)
	if e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("配置目录必须为当前用户独享")
	}
	return []string{"--user-data-dir=" + profile, "--app=" + origin + path, "--no-first-run", "--no-default-browser-check", "--disable-background-networking", "--disable-sync", "--disable-component-update", "--disable-breakpad", "--disable-extensions", "--disable-translate", "--window-size=1440,960", "--class=Zhiheng"}, nil
}
func run() error {
	mode := flag.String("mode", "", "选择 local 或 remote，成功后记住选择")
	update := flag.Bool("update", false, "从已授权的内网地址检查和安装签名更新")
	checkUpdate := flag.Bool("check-updates", false, "检查签名更新，不安装")
	version := flag.Bool("version", false, "显示版本")
	install := flag.String("install", "", "为当前用户安装或更新，指定内网平台根地址")
	page := flag.String("page", "home", "工作入口 home / ask / agents")
	verify := flag.Bool("check", false, "检查已安装文件、浏览器、内网解析和平台就绪状态")
	remove := flag.Bool("uninstall", false, "删除当前用户的程序和菜单项，保留浏览器配置")
	flag.Parse()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return errors.New("此安装命令适用于 Linux amd64 桌面环境")
	}
	if os.Geteuid() == 0 {
		return errors.New("请使用普通桌面用户运行")
	}
	if *version {
		fmt.Println(config.Version)
		return nil
	}
	if flag.NArg() != 0 || (*install != "" || *remove || *update || *checkUpdate) && flag.NFlag() != 1 {
		return errors.New("参数组合无效，请查看 --help")
	}
	p, e := directories()
	if e != nil {
		return e
	}
	if *remove {
		if e = p.uninstall(); e != nil {
			return e
		}
		fmt.Println("已卸载知衡桌面程序，保留独立用户配置。")
		return nil
	}
	if *install != "" {
		local := *install == "local"
		if local {
			cfg, err := p.localConfig()
			if err != nil {
				return err
			}
			*install = cfg.PublicURL
		}
		exe, e := os.Executable()
		if e != nil {
			return e
		}
		data, e := readLocal(exe, 64<<20)
		if e != nil {
			return e
		}
		if e = p.install(strings.TrimSuffix(*install, "/"), data); e != nil {
			return e
		}
		if local {
			if e = p.setMode("local"); e != nil {
				return e
			}
		}
		fmt.Println("已添加知衡应用菜单和智能问数、数字员工快捷入口。")
		return nil
	}
	m, e := p.verified()
	if e != nil {
		return fmt.Errorf("请先使用 --install 安装或检查本地文件 %w", e)
	}
	if *update || *checkUpdate {
		return p.update(*checkUpdate, *update)
	}
	selected, e := p.mode(*mode)
	if e != nil {
		return e
	}
	if !*verify {
		if e = p.update(false, false); e != nil {
			fmt.Fprintln(os.Stderr, "跳过本次自动更新，请核对内网更新策略或签名。")
		}
	}
	b, e := browser()
	if e != nil {
		return e
	}
	if selected == "local" {
		return p.runLocal(b, *page, *mode, *verify)
	}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if *verify {
		if e = check(ctx, m.Origin); e != nil {
			return e
		}
		if e = p.setMode(*mode); e != nil {
			return e
		}
		fmt.Println("安装文件、浏览器及平台就绪。")
		return nil
	}
	if e = private(ctx, m.Origin); e != nil {
		return e
	}
	args, e := p.arguments(m.Origin, *page)
	if e != nil {
		return e
	}
	if *mode != "" {
		if e = check(ctx, m.Origin); e != nil {
			return e
		}
		if e = p.setMode(*mode); e != nil {
			return e
		}
	}
	return syscall.Exec(b, append([]string{b}, args...), browserEnvironment())
}
