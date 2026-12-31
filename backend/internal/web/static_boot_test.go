package web

import (
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// Exercise the actual Vite entry points when a frontend build is present.
func TestMemberBootstrapAssets(t *testing.T) {
	const dist = "../../../frontend/dist"
	if _, err := os.Stat(dist + "/public/index.html"); os.IsNotExist(err) {
		t.Skip("run npm run build:docker in frontend first")
	}
	setupTestEnv(t)
	oldFS, oldRenderer, oldBase, oldDev := assetFs, templateRenderer, settings.Config.Http.BaseURL, settings.Env.IsDevMode
	t.Cleanup(func() {
		assetFs, templateRenderer, settings.Config.Http.BaseURL, settings.Env.IsDevMode = oldFS, oldRenderer, oldBase, oldDev
	})
	settings.Env.IsDevMode = false
	assetFs = os.DirFS(dist)
	templateRenderer = &TemplateRenderer{templates: template.Must(template.ParseFS(assetFs, indexTemplatePath()))}
	for _, base := range []string{"/", "/subpath/"} {
		settings.Config.Http.BaseURL = base
		mux := http.NewServeMux()
		configureHTTPRouter(mux, http.NewServeMux(), http.NewServeMux(), http.NewServeMux())
		get := func(path string) *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
			return rec
		}
		page := get(base)
		if page.Code != 200 {
			t.Fatalf("index: %d %s", page.Code, page.Body.String())
		}
		urls := regexp.MustCompile(`(?:src|href)="([^"]+\.(?:js|css|woff2)(?:\?[^"]*)?)"`).FindAllStringSubmatch(page.Body.String(), -1)
		seen := map[string]bool{}
		for _, match := range urls {
			path := match[1]
			if !strings.HasPrefix(path, base+"static/") {
				t.Fatalf("unexpected member asset URL: %s", path)
			}
			rec := get(path)
			if rec.Code != 200 || rec.Body.Len() == 0 || strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("asset %s: %d", path, rec.Code)
			}
			dir, _, _ := strings.Cut(strings.TrimPrefix(path, base+"static/"), "/")
			seen[dir] = true
		}
		if !seen["assets"] || !seen["fonts"] || !seen["css"] {
			t.Fatalf("missing bootstrap resources: %v", urls)
		}
		t.Logf("%s: loaded %d resources", base, len(urls))
		if missing := get(base + "static/assets/missing.js"); missing.Code != 404 || missing.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("missing asset must not be cached")
		}
	}
}
