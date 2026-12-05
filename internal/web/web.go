// web.go embeds the static frontend so the app ships as one binary
// (§2, §53).
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
)

//go:embed static/*
var staticFS embed.FS

// Handler returns an http.Handler serving the embedded UI.
//
// "/" and "/index.html" are served directly: http.FileServer answers a
// request for "/index.html" with a redirect to "./", which resolves back
// to "/" and creates an infinite redirect loop (observed as
// "ERR_TOO_MANY_REDIRECTS" in the browser).
func Handler() http.Handler {
	sub, err := fs.Sub(staticFS, "static")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch p := path.Clean(r.URL.Path); p {
		case "/", "/index.html":
			b, err := fs.ReadFile(sub, "index.html")
			if err != nil {
				http.Error(w, "index.html not found", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(b)
			return
		default:
			// Assets (app.js, style.css, ...). Disable directory
			// listing for any accidental trailing-slash paths.
			if len(p) > 0 && p[len(p)-1] == '/' {
				http.NotFound(w, r)
				return
			}
			fileServer.ServeHTTP(w, r)
		}
	})
}
