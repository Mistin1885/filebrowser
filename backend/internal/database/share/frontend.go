package share

import (
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

// PrepForFrontend builds API-safe ShareFrontend copies (never exposes backend Share fields).
// publicHost and publicScheme must be set when building share/download URLs (resolved in web/proxy.go).
// ownerLookup resolves share owner usernames from stable user ids; may be nil.
func PrepForFrontend(viewer *users.User, r *http.Request, publicHost, publicScheme string, ownerLookup func(uint64) string, links ...*Share) []*ShareFrontend {
	out := make([]*ShareFrontend, 0, len(links))
	for _, link := range links {
		if link == nil {
			continue
		}
		out = append(out, prepForFrontendOne(link, viewer, r, publicHost, publicScheme, ownerLookup))
	}
	return utils.NonNilSlice(out)
}

func copyShareFrontendFromShare(link *Share) ShareFrontend {
	snap := *link
	out := ShareFrontend{
		WorkspaceID: snap.WorkspaceID,
		ShareEditable: ShareEditable{
			FrontendShareInfo: snap.FrontendShareInfo,
			ShareLimits:       snap.ShareLimits,
		},
		ShareColumns: snap.ShareColumns,
	}
	// Clients only ever see the presented identifier (alias when set, otherwise hash).
	out.Hash = PresentedHash(link)
	out.CustomHash = link.Alias
	if snap.AllowedUsernames != nil {
		out.AllowedUsernames = append([]string(nil), snap.AllowedUsernames...)
	}
	if snap.SidebarLinks != nil {
		out.SidebarLinks = make([]users.SidebarLink, len(snap.SidebarLinks))
		copy(out.SidebarLinks, snap.SidebarLinks)
	}
	return out
}

func prepForFrontendOne(link *Share, viewer *users.User, r *http.Request, publicHost, publicScheme string, ownerLookup func(uint64) string) *ShareFrontend {
	snap := *link
	out := copyShareFrontendFromShare(link)
	out.HasPassword = snap.HasPassword()
	if snap.UserID != 0 && ownerLookup != nil {
		out.Username = ownerLookup(snap.UserID)
	}
	if sourceInfo, ok := resolveSource(snap.SourcePath); ok {
		out.PathExists = utils.CheckPathExists(filepath.Join(sourceInfo.Path, out.Path))
	}
	if viewer != nil {
		out.CanEditShare = snap.UserCanEdit(viewer)
		if out.CanEditShare {
			out.SourceURL = snap.SourceURL(viewer)
		}
	}
	out.SingleFileShare = snap.IsSingleFileShare()
	if r != nil && publicHost != "" {
		out.DownloadURL = snap.LinkURL(publicHost, publicScheme, true)
		out.ShareURL = snap.LinkURL(publicHost, publicScheme, false)
	}
	return &out
}

func (l *Share) LinkURL(host, scheme string, download bool) string {
	return linkURL(host, scheme, l.routePrefix(), PresentedHash(l), download, l.HasPassword())
}

// TokenDownloadURL uses the stored hash and the same audience as the share page.
func (l *Share) TokenDownloadURL(host, scheme, token string) string {
	return linkURL(host, scheme, l.routePrefix(), l.Hash, true, false) + "&token=" + url.QueryEscape(token)
}

func PublicShareURL(host, scheme, hash string, isDirectDownload bool, hasPassword bool) string {
	return linkURL(host, scheme, "public", hash, isDirectDownload, hasPassword)
}

func linkURL(host, scheme, prefix, hash string, download, password bool) string {
	origin := settings.Config.Http.ExternalUrl
	if origin == "" {
		origin = fmt.Sprintf("%s://%s", scheme, host)
	}
	base := strings.TrimRight(origin, "/") + "/" + strings.Trim(settings.Config.Http.BaseURL, "/")
	base = strings.TrimRight(base, "/") + "/" + prefix
	if download && !password {
		return base + "/api/resources/download?hash=" + hash
	}
	page := base + "/share/" + hash
	if download {
		page += "?download=true"
	}
	return page
}
