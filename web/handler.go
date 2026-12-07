package web

import (
	"bytes"
	"encoding/json"
	"html"
	"html/template"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"
)

// Options modifies the served shell. Zero value is the production shell.
type Options struct {
	// DemoAccounts is a JSON array stamped into the shell so the login page can
	// show the public demo sign-ins. Empty on any other server.
	DemoAccounts string

	// Legal stamps the marker that makes the SPA link to /imprint and /privacy.
	Legal bool

	// Bootstrap returns the JSON payload the shell stamps into
	// script#tstamps-bootstrap, so a signed-in first load needs no round trip to
	// /api/v1/me. The bytes go into a script element unchanged, so they must be
	// JSON built with json.Marshal, which escapes <, > and &. A nil function, or
	// an error, stamps the anonymous payload and the SPA asks /api/v1/me as
	// before. The hosted flag is the one the shell was built with, so the
	// payload and the meta marker cannot disagree.
	Bootstrap func(hosted bool, r *http.Request) ([]byte, error)
}

// shellData is what index.html asks for: the request origin for the canonical
// and Open Graph URLs, the meta tags that mark hosted, demo and legal servers,
// and the bootstrap payload for the SPA.
type shellData struct {
	Origin    string
	Head      template.HTML
	Bootstrap template.JS
}

func isLoopbackPeer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.Trim(r.RemoteAddr, "[]")
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func lastCSVValue(h string) string {
	if h == "" {
		return ""
	}
	parts := strings.Split(h, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		if v := strings.TrimSpace(parts[i]); v != "" {
			return v
		}
	}
	return ""
}

// requestOrigin is the scheme and host the browser used, so the canonical and
// Open Graph URLs point at the server that answered.
func requestOrigin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || (isLoopbackPeer(r) && strings.EqualFold(lastCSVValue(r.Header.Get("X-Forwarded-Proto")), "https")) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// parseShell reads index.html as an html/template. Vite keeps the template
// actions in dist/index.html, so the same file is the Vite entry and the Go
// shell. A missing or broken template leaves the caller to serve the file
// untouched.
func parseShell(sub fs.FS) *template.Template {
	src, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		return nil
	}
	shell, err := template.New("shell").Parse(string(src))
	if err != nil {
		slog.Error("parse the shell template", "error", err)
		return nil
	}
	return shell
}

// head returns the meta tags a server stamps into the shell. Every value is a
// constant or HTML-escaped here, so the assembled markup is safe by
// construction.
func (o Options) head(hosted bool) template.HTML {
	var b strings.Builder
	if hosted {
		b.WriteString(`<meta name="tstamps-hosted" content="1">`)
	}
	if o.DemoAccounts != "" {
		b.WriteString(`<meta name="tstamps-demo" content="` + html.EscapeString(o.DemoAccounts) + `">`)
	}
	if o.Legal {
		b.WriteString(`<meta name="tstamps-legal" content="1">`)
	}
	return template.HTML(b.String())
}

// anonymousBootstrap is the payload for a shell whose server did not build one:
// the SPA then asks /api/v1/me, which is the old behaviour.
func anonymousBootstrap(hosted bool) []byte {
	payload, _ := json.Marshal(struct {
		SessionLoaded bool `json:"session_loaded"`
		Hosted        bool `json:"hosted"`
	}{SessionLoaded: false, Hosted: hosted})
	return payload
}

// renderShell executes the shell template for one request.
func (o Options) renderShell(shell *template.Template, hosted bool, r *http.Request) ([]byte, error) {
	payload := anonymousBootstrap(hosted)
	if o.Bootstrap != nil {
		body, err := o.Bootstrap(hosted, r)
		if err != nil {
			slog.Error("build the shell bootstrap; the SPA asks /api/v1/me", "error", err)
		} else if len(body) > 0 {
			payload = body
		}
	}
	var buf bytes.Buffer
	err := shell.Execute(&buf, shellData{
		Origin:    requestOrigin(r),
		Head:      o.head(hosted),
		Bootstrap: template.JS(payload),
	})
	return buf.Bytes(), err
}

// handler serves the SPA and falls back to index.html for client-side routes. A
// missing path with an extension or under /assets/ is a real 404, so a missing
// hashed asset never answers with HTML. /docs is served from the VitePress
// build in dist/docs and never falls back to the SPA.
func handler(sub fs.FS, hosted bool, opts ...Options) http.Handler {
	var options Options
	if len(opts) > 0 {
		options = opts[0]
	}
	files := http.FileServerFS(sub)
	shell := parseShell(sub)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || name == "." {
			name = "index.html"
		}

		fallback := false
		if file, under := resolveDocs(name, sub); under {
			if file == "" {
				http.NotFound(w, r)
				return
			}
			name = file
		} else if strings.HasPrefix(name, ".vite/") {
			// Vite writes the build manifest into dist for check-bundle.mjs. It is
			// build metadata, not a served asset.
			http.NotFound(w, r)
			return
		} else if info, err := fs.Stat(sub, name); err == nil && info.IsDir() {
			name = path.Join(name, "index.html")
			if _, err := fs.Stat(sub, name); err != nil {
				http.NotFound(w, r)
				return
			}
		} else if _, err := fs.Stat(sub, name); err != nil {
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
			name = "index.html"
			fallback = true
		}
		r = r.Clone(r.Context())
		if name == "index.html" || strings.HasSuffix(name, "/index.html") {
			// Only the landing page is meant to be indexed; every other client
			// route is the same shell, so keep crawlers out of it.
			if fallback {
				w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			}
			// FileServer redirects an explicit index.html path to its directory,
			// which would loop with clean URLs. Serve the directory instead.
			w.Header().Set("Cache-Control", "no-store")
			if name == "index.html" && shell != nil {
				page, err := options.renderShell(shell, hosted, r)
				if err != nil {
					slog.Error("render the shell", "error", err)
					http.Error(w, "the page could not be rendered", http.StatusInternalServerError)
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(page)
				return
			}
			r.URL.Path = "/" + strings.TrimSuffix(name, "index.html")
		} else {
			if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "docs/assets/") || strings.HasPrefix(name, "screenshots/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			r.URL.Path = "/" + name
		}
		files.ServeHTTP(w, r)
	})
}
