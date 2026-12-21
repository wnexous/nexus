// Package web serves the web app, which "npm run build" puts in dist.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// dist has only .gitkeep until the app is built.
//
//go:embed all:dist
var dist embed.FS

// Handler serves the app.
func Handler() http.Handler {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return handler(files)
}

// handler serves files, and index.html for the app's own routes.
func handler(files fs.FS) http.Handler {
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		// Only Nexus itself shows its pages in a frame: the windows of the desk.
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("X-Robots-Tag", "noindex, nofollow") // it is nobody's to find
		// A browser that came by HTTPS comes only by it from then on. One that
		// came by HTTP, as inside the network, doesn't mind this.
		h.Set("Strict-Transport-Security", "max-age=15552000")
		// blob: is what the page itself makes of a file chosen in it, to show
		// it before it is sent: a picture pasted in the chat, say.
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data: blob:; media-src 'self' blob:; frame-ancestors 'self'; base-uri 'none'; form-action 'self'")

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if strings.HasPrefix(name, "assets/") { // their names change with their content
			if info, err := fs.Stat(files, name); err != nil || info.IsDir() {
				http.NotFound(w, r)
				return
			}
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
			server.ServeHTTP(w, r)
			return
		}
		h.Set("Cache-Control", "no-cache")
		// The files at the top, as the icons and the manifest that let a
		// phone install the app: as they are, but asked again each time.
		if name != "" && name != "index.html" && !strings.Contains(name, "/") {
			if info, err := fs.Stat(files, name); err == nil && !info.IsDir() {
				if path.Ext(name) == ".webmanifest" {
					h.Set("Content-Type", "application/manifest+json")
				}
				server.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			http.Error(w, `the web app isn't built: run "npm run build" in web/`, http.StatusNotFound)
			return
		}
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.Write(index)
	})
}
