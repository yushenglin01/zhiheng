//go:build !darwin && !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"zhiheng/internal/extensions"
)

func main() {
	if len(os.Args) == 4 && (os.Args[1] == "mcp-stdio" || os.Args[1] == "extension-stdio") {
		if os.Geteuid() == 0 || extensions.Stdio(os.Args[2], os.Args[3]) != nil {
			os.Exit(1)
		}
		return
	}
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" {
			if path, err := exec.LookPath("zenity"); err == nil && filepath.IsAbs(path) {
				_ = exec.Command(path, "--error", "--no-markup", "--title=知衡", "--text="+e.Error()).Run()
			}
		}
		os.Exit(1)
	}
}
