//go:build !windows

package main

import (
	"os"
	"syscall"
)

func userOnly(_ string, st os.FileInfo) bool {
	stat, ok := st.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && st.Mode().Perm()&0077 == 0
}
