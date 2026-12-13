// Package web embeds and serves the built frontend.
package web

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler serves embedded dist assets with SPA fallback and API 404 handling.
func Handler() http.Handler {
	root, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}
	return &handler{root: root}
}

type handler struct {
	root fs.FS
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"detail":"接口不存在"}`))
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	if strings.HasPrefix(name, "assets/") {
		if data, err := fs.ReadFile(h.root, name); err == nil {
			writeAsset(w, r, name, data, "public, max-age=31536000, immutable")
			return
		}
		http.NotFound(w, r)
		return
	}
	if data, err := fs.ReadFile(h.root, name); err == nil && name != "index.html" {
		writeAsset(w, r, name, data, "no-cache")
		return
	}
	data, err := fs.ReadFile(h.root, "index.html")
	if err != nil {
		http.Error(w, "index.html missing", http.StatusInternalServerError)
		return
	}
	writeAsset(w, r, "index.html", data, "no-cache")
}

func writeAsset(w http.ResponseWriter, r *http.Request, name string, data []byte, cache string) {
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", cache)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}
