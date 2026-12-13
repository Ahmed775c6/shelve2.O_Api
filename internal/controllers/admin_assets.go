package controllers

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	webassets "github.com/AhmedA3001894/Shelve_Api.git/internal/api"
)

func (a *API) serveUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		methodNotAllowed(w, "GET, HEAD")
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/usage/")
	if r.URL.Path == "/usage" || name == "" {
		name = "index.html"
	}
	name = strings.Trim(name, "/")
	if name == "" {
		name = "index.html"
	}
	if !fs.ValidPath(name) || strings.Contains(name, "\\") {
		http.NotFound(w, r)
		return
	}
	content, err := webassets.UsageFiles.ReadFile("usage_next/out/" + name)
	if errors.Is(err, fs.ErrNotExist) && !strings.Contains(name, ".") {
		name += ".html"
		content, err = webassets.UsageFiles.ReadFile("usage_next/out/" + name)
	}
	if errors.Is(err, fs.ErrNotExist) {
		if !strings.Contains(name, ".") || strings.HasSuffix(name, ".html") {
			content, err = webassets.UsageFiles.ReadFile("usage_next/out/index.html")
			if err == nil {
				name = "index.html"
			}
		}
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		}
	}
	if err != nil {
		log.Printf("admin dashboard asset read failed: %v", err)
		http.Error(w, "Dashboard unavailable", http.StatusInternalServerError)
		return
	}
	contentType := mime.TypeByExtension("." + strings.TrimPrefix(name[strings.LastIndex(name, ".")+1:], "."))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasSuffix(name, ".html") {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; connect-src 'self'")
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		return
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(content))
}
