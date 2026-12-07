package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// shellHTML is the shape of index.html: the template actions Vite keeps for the
// Go handler.
const shellHTML = `<!doctype html>
<html>
  <head>
    <link rel="canonical" href="{{.Origin}}/" vite-ignore />
    <meta property="og:url" content="{{.Origin}}/" />
    <meta property="og:image" content="{{.Origin}}/screenshots/timeline.webp" />
    {{.Head}}
  </head>
  <body>
    <div id="app"></div>
    <script type="application/json" id="tstamps-bootstrap">{{.Bootstrap}}</script>
  </body>
</html>`

func shellFS() fstest.MapFS {
	return fstest.MapFS{"index.html": {Data: []byte(shellHTML)}}
}

func TestHandlerServesDocsWithoutSPAFallback(t *testing.T) {
	sub := fstest.MapFS{
		"index.html":         {Data: []byte("app")},
		"docs/index.html":    {Data: []byte("docs home")},
		"docs/cli.html":      {Data: []byte("cli")},
		"docs/assets/app.js": {Data: []byte("docs js")},
	}

	tests := []struct {
		path   string
		status int
		body   string
		cache  string
		robots string
	}{
		{"/", http.StatusOK, "app", "no-store", ""},
		{"/docs", http.StatusOK, "docs home", "no-store", ""},
		{"/docs/", http.StatusOK, "docs home", "no-store", ""},
		{"/docs/cli", http.StatusOK, "cli", "", ""},
		{"/docs/cli/", http.StatusOK, "cli", "", ""},
		{"/docs/assets/app.js", http.StatusOK, "docs js", "public, max-age=31536000, immutable", ""},
		{"/timeline", http.StatusOK, "app", "no-store", "noindex, nofollow"},
		{"/login", http.StatusOK, "app", "no-store", "noindex, nofollow"},
		{"/docs/missing", http.StatusNotFound, "", "", ""},
		{"/assets/missing.js", http.StatusNotFound, "", "", ""},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler(sub, false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if tt.body != "" && rec.Body.String() != tt.body {
				t.Fatalf("body = %q, want %q", rec.Body.String(), tt.body)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.cache {
				t.Fatalf("cache = %q, want %q", got, tt.cache)
			}
			if got := rec.Header().Get("X-Robots-Tag"); got != tt.robots {
				t.Fatalf("robots = %q, want %q", got, tt.robots)
			}
		})
	}
}

func TestDemoAccountsAreStampedIntoTheShell(t *testing.T) {
	rec := httptest.NewRecorder()
	handler(shellFS(), true, Options{DemoAccounts: `[{"email":"ada@example.com","password":"demo"}]`}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `name="tstamps-demo"`) || !strings.Contains(body, "ada@example.com") {
		t.Fatalf("demo shell = %q, want the demo marker with its accounts", body)
	}
	if !strings.Contains(body, `name="tstamps-hosted"`) {
		t.Fatalf("demo shell lost the hosted marker: %q", body)
	}

	rec = httptest.NewRecorder()
	handler(shellFS(), true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(rec.Body.String(), "tstamps-demo") {
		t.Fatalf("plain shell carries the demo marker: %q", rec.Body.String())
	}
}

func TestHostedHandlerMarksOnlyTheShell(t *testing.T) {
	sub := fstest.MapFS{
		"index.html":      {Data: []byte(shellHTML)},
		"docs/index.html": {Data: []byte("docs home")},
	}

	rec := httptest.NewRecorder()
	handler(sub, true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `<meta name="tstamps-hosted" content="1">`) {
		t.Fatalf("hosted shell = %q, want the hosted marker", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler(sub, false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(rec.Body.String(), "tstamps-hosted") {
		t.Fatalf("one-workspace shell carries the hosted marker: %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler(sub, true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/docs/", nil))
	if rec.Body.String() != "docs home" {
		t.Fatalf("hosted docs = %q, want the manual, not the marked shell", rec.Body.String())
	}
}

func TestHandlerReplacesOriginInIndex(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	req.Host = "time.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")

	handler(shellFS(), false).ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, `<link rel="canonical" href="https://time.example.com/"`) {
		t.Fatalf("canonical href not replaced: %s", body)
	}
	if !strings.Contains(body, `<meta property="og:url" content="https://time.example.com/"`) {
		t.Fatalf("og:url content not replaced: %s", body)
	}
	if !strings.Contains(body, `content="https://time.example.com/screenshots/timeline.webp"`) {
		t.Fatalf("og:image content not replaced: %s", body)
	}

	// Untrusted non-loopback peer cannot spoof X-Forwarded-Proto.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.1:12345"
	req.Host = "time.example.com"
	req.Header.Set("X-Forwarded-Proto", "https")

	handler(shellFS(), false).ServeHTTP(rec, req)
	body = rec.Body.String()
	if !strings.Contains(body, `<link rel="canonical" href="http://time.example.com/"`) {
		t.Fatalf("untrusted X-Forwarded-Proto was accepted: %s", body)
	}
}

func TestHandlerCachesScreenshots(t *testing.T) {
	sub := fstest.MapFS{
		"screenshots/timeline.webp": {Data: []byte("img")},
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/screenshots/timeline.webp", nil)
	handler(sub, false).ServeHTTP(rec, req)
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("screenshot cache = %q, want immutable", got)
	}
}

func TestHostedHandlerMarksConfiguredLegalPages(t *testing.T) {
	rec := httptest.NewRecorder()
	handler(shellFS(), true, Options{Legal: true}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), `<meta name="tstamps-legal" content="1">`) {
		t.Fatalf("shell without the legal marker: %q", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	handler(shellFS(), true).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if strings.Contains(rec.Body.String(), "tstamps-legal") {
		t.Fatalf("unconfigured instance carries the legal marker: %q", rec.Body.String())
	}
}

func TestHandlerStampsTheBootstrap(t *testing.T) {
	payload := func(path string) func(bool, *http.Request) ([]byte, error) {
		return func(_ bool, r *http.Request) ([]byte, error) {
			return json.Marshal(map[string]string{"path": path, "seen": r.URL.Path})
		}
	}

	rec := httptest.NewRecorder()
	handler(shellFS(), true, Options{Bootstrap: payload("first")}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/login", nil))
	if body := rec.Body.String(); !strings.Contains(body, `{"path":"first","seen":"/login"}`) {
		t.Fatalf("shell does not carry the bootstrap: %q", body)
	}

	// The payload is built per request, not once per server.
	rec = httptest.NewRecorder()
	handler(shellFS(), true, Options{Bootstrap: payload("second")}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/timeline", nil))
	if body := rec.Body.String(); !strings.Contains(body, `{"path":"second","seen":"/timeline"}`) {
		t.Fatalf("shell does not carry its own bootstrap: %q", body)
	}
}

// TestHandlerEscapesTheBootstrap proves the script payload cannot close its own
// element: a name or email with </script> stays text inside the JSON.
func TestHandlerEscapesTheBootstrap(t *testing.T) {
	escaped := func(bool, *http.Request) ([]byte, error) {
		return json.Marshal(map[string]string{"name": `</script><b>Ada</b>`})
	}

	rec := httptest.NewRecorder()
	handler(shellFS(), true, Options{Bootstrap: escaped}).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	body := rec.Body.String()
	if strings.Contains(body, `</script><b>`) {
		t.Fatalf("the bootstrap closed its script element: %q", body)
	}
	if !strings.Contains(body, `\u003c/script\u003e\u003cb\u003eAda\u003c/b\u003e`) {
		t.Fatalf("the bootstrap is not escaped: %q", body)
	}
}

func TestHandlerFallsBackToTheAnonymousShell(t *testing.T) {
	failing := func(bool, *http.Request) ([]byte, error) { return nil, errors.New("no session store") }

	for name, opts := range map[string]Options{
		"error":    {Bootstrap: failing},
		"no boots": {},
	} {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler(shellFS(), true, opts).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			body := rec.Body.String()
			if !strings.Contains(body, `<script type="application/json" id="tstamps-bootstrap">{"session_loaded":false,"hosted":true}</script>`) {
				t.Fatalf("shell has no anonymous bootstrap: %q", body)
			}
		})
	}

	rec := httptest.NewRecorder()
	handler(shellFS(), false, Options{Bootstrap: failing}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if body := rec.Body.String(); !strings.Contains(body, `"hosted":false`) {
		t.Fatalf("one-workspace shell does not say it is not hosted: %q", body)
	}
}

func TestHandlerPassesTheHostedFlagToTheBootstrap(t *testing.T) {
	seen := make(chan bool, 2)
	bootstrap := func(hosted bool, _ *http.Request) ([]byte, error) {
		seen <- hosted
		return json.Marshal(map[string]bool{"hosted": hosted})
	}

	for _, hosted := range []bool{true, false} {
		rec := httptest.NewRecorder()
		handler(shellFS(), hosted, Options{Bootstrap: bootstrap}).
			ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if got := <-seen; got != hosted {
			t.Fatalf("bootstrap hosted = %v, want %v", got, hosted)
		}
		if body := rec.Body.String(); !strings.Contains(body, `"hosted":`+map[bool]string{true: "true", false: "false"}[hosted]) {
			t.Fatalf("payload does not carry hosted=%v: %q", hosted, body)
		}
	}
}

func TestHandlerDoesNotServeTheViteManifest(t *testing.T) {
	sub := fstest.MapFS{
		"index.html":          {Data: []byte(shellHTML)},
		".vite/manifest.json": {Data: []byte(`{"src/main.ts":{"file":"assets/main.js"}}`)},
	}

	rec := httptest.NewRecorder()
	handler(sub, false).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/.vite/manifest.json", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

// TestIndexHTMLIsTheShellTemplate guards the Vite and Go contract: index.html is
// both the entry Vite builds and the html/template the Go handler renders, so
// its actions must survive a build.
func TestIndexHTMLIsTheShellTemplate(t *testing.T) {
	shell := parseShell(os.DirFS("."))
	if shell == nil {
		t.Fatal("index.html does not parse as the shell template")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "time.example.com"
	page, err := Options{}.renderShell(shell, true, req)
	if err != nil {
		t.Fatalf("render the shell: %v", err)
	}

	body := string(page)
	for _, want := range []string{
		`<link rel="canonical" href="http://time.example.com/"`,
		`<meta property="og:url" content="http://time.example.com/"`,
		`<meta property="og:image" content="http://time.example.com/screenshots/timeline.webp"`,
		`<meta name="tstamps-hosted" content="1">`,
		`<div id="app"></div>`,
		`<noscript>`,
		`<script type="application/json" id="tstamps-bootstrap">{"session_loaded":false,"hosted":true}</script>`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("the shell is missing %q", want)
		}
	}
	if strings.Contains(body, "{{.") {
		t.Fatalf("the shell kept a template action")
	}
}
