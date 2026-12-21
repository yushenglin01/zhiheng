package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:assets
var embedded embed.FS

func Handler() http.Handler {
	assets, _ := fs.Sub(embedded, "assets")
	files := http.FileServer(http.FS(assets))
	index, _ := fs.ReadFile(assets, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		file := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if strings.HasPrefix(file, "assets/") || file == "mark.svg" || file == "zh-chat.js" {
			if _, err := fs.Stat(assets, file); err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=86400")
			files.ServeHTTP(w, r)
			return
		}
		if len(index) == 0 {
			http.Error(w, "Vue application not built", 503)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		// Gin's NoRoute starts with status 404. SPA routes are successful HTML responses.
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(index)
		}
	})
}
