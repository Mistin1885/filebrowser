package web

import (
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// This mux never invokes member authentication, including optional/expired sessions.
// The only credential accepted here besides the URL is a share-specific password.
func registerPublicFiles(routes *http.ServeMux) {
	routes.HandleFunc("GET /share/{fileHash}", publicFilePage)
	routes.HandleFunc("GET /share/{fileHash}/{$}", publicFilePage)
	// No catch-all static file server here. Only the standalone viewer build is reachable.
	for _, name := range []string{"viewer.js", "viewer.css"} {
		routes.HandleFunc("GET /static/"+name, func(w http.ResponseWriter, r *http.Request) {
			data, err := fs.ReadFile(assetFs, "guest/"+name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			setContentType(w, name)
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(data)
		})
	}
	for _, action := range []string{"info", "view", "download"} {
		routes.HandleFunc("GET /api/resources/"+action, withoutUser(publicFile(action)))
	}
}

var publicPage = template.Must(template.New("guest").Parse(`<!doctype html>
<html lang="zh-TW"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>公開分享</title><link rel="icon" href="data:,"><link rel="stylesheet" href="{{.Base}}public/static/viewer.css">
<script defer src="{{.Base}}public/static/viewer.js"></script></head>
<body><div id="app" data-base="{{.Base}}" data-hash="{{.Hash}}">載入中…</div></body></html>`))

func publicFilePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	_ = publicPage.Execute(w, struct{ Base, Hash string }{settings.Config.Http.BaseURL, r.PathValue("fileHash")})
}

func publicFile(action string) handleFunc {
	return func(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
		w.Header().Set("Cache-Control", "no-store")
		hash := r.URL.Query().Get("hash")
		link, err := state.GetShare(hash)
		if err != nil || !link.PublicLink || checkWorkspaceShare(nil, &link) != nil {
			return http.StatusNotFound, fmt.Errorf("file unavailable")
		}
		source, ok := settings.Config.Server.SourceMap[link.SourcePath]
		if !ok || source.Config.Private {
			return http.StatusForbidden, fmt.Errorf("file unavailable")
		}
		owner, err := state.UserForShareOwner(link)
		if err != nil || !state.AccessPermitted(link.SourcePath, utils.IndexPathFromNormalized(link.Path, true), owner.Username) {
			return http.StatusForbidden, fmt.Errorf("file unavailable")
		}
		d.User = &users.User{FrontendUser: users.FrontendUser{Username: "anonymous"}}
		d.ShareUser = &owner
		d.Share = link
		// Keep share download grants only for downloads. Never accept a client path or inline flag.
		token := r.URL.Query().Get("token")
		r.URL.RawQuery = ""
		if action == "download" && token != "" {
			r.URL.RawQuery = "token=" + url.QueryEscape(token)
		}
		if status, err := AuthenticateShareRequest(w, r, link); status != http.StatusOK || err != nil {
			return status, fmt.Errorf("share password required")
		}
		if status, err := publicShareDownloadLimits(d); err != nil {
			return status, err
		}
		name := filepath.Base(link.Path)
		switch action {
		case "info":
			return RenderJSON(w, r, map[string]any{"name": name, "view": !link.DisableFileViewer, "download": !link.DisableDownload})
		case "download":
			return publicDownloadHandler(w, r, d)
		case "view":
			if link.DisableFileViewer {
				return http.StatusForbidden, fmt.Errorf("preview unavailable")
			}
			// Never serve active web content inline on the application origin.
			switch strings.ToLower(filepath.Ext(name)) {
			case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".avif", ".bmp", ".pdf", ".mp4", ".webm", ".mov", ".mp3", ".wav", ".ogg", ".m4a":
			case ".txt", ".log", ".csv", ".md", ".json", ".yaml", ".yml", ".xml", ".tsv", ".py", ".go", ".js", ".css", ".html", ".sh":
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			default:
				return http.StatusUnsupportedMediaType, fmt.Errorf("preview unavailable")
			}
			return ServeSingleFile(w, r, d, source.Name, link.Path, name, ServeSingleFileOptions{ForceInline: true})
		}
		return http.StatusNotFound, nil
	}
}
