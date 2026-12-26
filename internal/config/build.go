package config

import (
	"encoding/hex"
	"os"
	"runtime/debug"
	"strings"
)

// BuildRevision is empty for builds without VCS metadata, e.g. offline source
// archives. Only expose the abbreviated revision and the working tree marker.
func BuildRevision() string {
	info, ok := debug.ReadBuildInfo()
	if ok {
		if revision := shortRevision(info.Settings); revision != "" {
			return revision
		}
	}
	// The offline platform binary is reproducible without a Git checkout.
	return displayRevision(os.Getenv("ZH_IMAGE_REVISION"))
}

func shortRevision(settings []debug.BuildSetting) string {
	var revision, modified string
	for _, setting := range settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			if setting.Value == "true" {
				modified = "+dirty"
			}
		}
	}
	return displayRevision(revision + modified)
}

func displayRevision(raw string) string {
	revision := strings.TrimSuffix(raw, "+dirty")
	if len(revision) != 40 && len(revision) != 64 {
		return ""
	}
	if _, err := hex.DecodeString(revision); err != nil {
		return ""
	}
	return revision[:12] + raw[len(revision):]
}
