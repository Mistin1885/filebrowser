package web

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
)

// Never trust a share visitor's optional/expired authentication. Internal shares
// require a live session or API token on every metadata and file request.
func authenticateWorkspaceShare(w http.ResponseWriter, r *http.Request, d *Context, link *share.Share) error {
	if !state.WorkspacesEnabled() {
		return nil
	}
	status, err := withUserHelper(nil)(w, r, d)
	if err != nil || status != http.StatusOK {
		return workspaces.ErrForbidden
	}
	return authorizeWorkspaceShare(d.User, link)
}
func authorizeWorkspaceShare(visitor *users.User, link *share.Share) error {
	if link.PublicLink || visitor == nil || visitor.ID == 0 {
		return workspaces.ErrForbidden
	}
	return checkWorkspaceShare(visitor, link)
}

// A nil visitor is valid only on the isolated public file endpoints.
func checkWorkspaceShare(visitor *users.User, link *share.Share) error {
	if (visitor == nil) != link.PublicLink || link.WorkspaceID == "" || (link.Expire > 0 && link.Expire <= time.Now().Unix()) {
		return workspaces.ErrForbidden
	}
	owner, err := state.UserForShareOwner(*link)
	if err != nil {
		return workspaces.ErrForbidden
	}
	scope, _, err := workspaceScope(&owner, link.WorkspaceID)
	if err != nil {
		return err
	}
	source, _, err := state.WorkspaceSource()
	if err != nil {
		return err
	}
	if link.SourcePath != source || !(link.Path == scope || strings.HasPrefix(link.Path, scope+"/")) {
		return workspaces.ErrForbidden
	}
	ownerScoped, err := scopedWorkspaceUser(&owner, link.WorkspaceID)
	if err != nil {
		return err
	}
	ownerCaps, _ := ownerScoped.FilePermsForSourcePath(source)
	// Ensure the share root itself cannot be exchanged for an escaping symlink.
	root, err := filepath.EvalSymlinks(filepath.Join(source, scope))
	if err != nil {
		return workspaces.ErrForbidden
	}
	target, err := filepath.EvalSymlinks(filepath.Join(source, link.Path))
	if err != nil {
		return workspaces.ErrForbidden
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return workspaces.ErrForbidden
	}
	identity, err := workspaces.Identity(target)
	if err != nil || identity != link.WorkspaceIdentity {
		return workspaces.ErrForbidden
	}
	if link.PublicLink {
		if !ownerScoped.Permissions.Share {
			return workspaces.ErrForbidden
		}
		link.DisableDownload = link.DisableDownload || !ownerCaps.Download
		link.DisableFileViewer = link.DisableFileViewer || !ownerCaps.View
		return restrictPublicFile(link, target)
	}
	visitorSpace := "personal"
	if strings.HasPrefix(link.WorkspaceID, "team-") {
		visitorSpace = link.WorkspaceID
	}
	visitorScoped, err := scopedWorkspaceUser(visitor, visitorSpace)
	if err != nil {
		return err
	}
	visitorCaps, _ := visitorScoped.FilePermsForSourcePath(source)
	caps := users.IntersectSourceFilePermissions(ownerCaps, visitorCaps)
	link.AllowCreate = link.AllowCreate && caps.Create
	link.AllowModify = link.AllowModify && caps.Modify
	link.AllowDelete = link.AllowDelete && caps.Delete
	link.DisableDownload = link.DisableDownload || !caps.Download
	link.DisableFileViewer = link.DisableFileViewer || !caps.View
	if strings.HasPrefix(link.WorkspaceID, "team-") {
		_, role, err := workspaceScope(visitor, link.WorkspaceID)
		if err != nil {
			return err
		}
		if role == workspaces.Viewer {
			link.AllowCreate = false
			link.AllowModify = false
			link.AllowDelete = false
			link.AllowReplacements = false
		}
		return nil
	}
	if visitor.ID == owner.ID || slices.Contains(link.RecipientIDs, visitor.ID) {
		return nil
	}
	store, err := state.Workspaces()
	if err != nil {
		return err
	}
	for _, id := range link.AllowedGroupIDs {
		if _, err := store.Role(id, visitor.ID); err == nil {
			return nil
		}
	}
	return workspaces.ErrForbidden
}
func restrictPublicFile(link *share.Share, target string) error {
	info, err := os.Stat(target)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("public links require a single regular file")
	}
	link.AllowCreate, link.AllowModify, link.AllowDelete, link.AllowReplacements = false, false, false, false
	link.DisableAnonymous, link.PerUserDownloadLimit, link.EnableOnlyOffice = false, false, false
	link.DisableSidebar, link.DisableLoginOption, link.HideNavButtons = true, true, true
	link.ShareType = "normal"
	link.SidebarLinks, link.AllowedUsernames, link.AllowedGroupIDs = nil, nil, nil
	link.RecipientIDs, link.RecipientNames = nil, nil
	return nil
}

func bindWorkspaceShare(link *share.Share, u *users.User, id string) error {
	if !state.WorkspacesEnabled() {
		return nil
	}
	if link.WorkspaceID != "" && link.WorkspaceID != id {
		return workspaces.ErrForbidden
	}
	if _, _, err := workspaceScope(u, id); err != nil {
		return err
	}
	existing := link.WorkspaceID != ""
	source, _, err := state.WorkspaceSource()
	if err != nil {
		return err
	}
	identity, err := workspaces.Identity(filepath.Join(source, link.Path))
	if err != nil {
		return err
	}
	if existing && link.WorkspaceIdentity != identity {
		return fmt.Errorf("shared file was replaced; create a new share")
	}
	link.WorkspaceIdentity = identity
	link.WorkspaceID = id
	if link.PublicLink {
		return restrictPublicFile(link, filepath.Join(source, link.Path))
	}
	link.DisableAnonymous = true
	preserveRecipients := existing && slices.Equal(link.AllowedUsernames, link.RecipientNames)
	if !preserveRecipients {
		link.RecipientIDs = nil
	}
	if strings.HasPrefix(id, "team-") {
		// Team ownership/membership is authoritative; links cannot create new members.
		link.AllowedUsernames = nil
		link.AllowedGroupIDs = nil
		return nil
	}
	if !preserveRecipients && len(link.AllowedUsernames) > 0 {
		accounts, err := state.GetAllUsers()
		if err != nil {
			return err
		}
		for _, name := range link.AllowedUsernames {
			var recipient *users.User
			for i := range accounts {
				if strings.EqualFold(accounts[i].AccountName(), strings.TrimSpace(name)) {
					if recipient != nil {
						return fmt.Errorf("ambiguous recipient account")
					}
					recipient = &accounts[i]
				}
			}
			if recipient == nil {
				return fmt.Errorf("share recipient does not exist")
			}
			if !slices.Contains(link.RecipientIDs, recipient.ID) {
				link.RecipientIDs = append(link.RecipientIDs, recipient.ID)
			}
		}
	}
	link.RecipientNames = append([]string(nil), link.AllowedUsernames...)
	store, err := state.Workspaces()
	if err != nil {
		return err
	}
	available, err := store.Groups(u.ID, u.Permissions.Admin, false)
	if err != nil {
		return err
	}
	for _, id := range link.AllowedGroupIDs {
		found := false
		for _, g := range available {
			if g.ID == id {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("recipient group is not available")
		}
	}
	if len(link.RecipientIDs) == 0 && len(link.AllowedGroupIDs) == 0 {
		return fmt.Errorf("My Files sharing requires at least one named user or group")
	}
	return nil
}

func workspaceSharedHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !state.WorkspacesEnabled() {
		return http.StatusNotFound, nil
	}
	links, err := state.GetAllShares()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	type sharedItem struct {
		Hash  string `json:"hash"`
		Name  string `json:"name"`
		Owner string `json:"owner"`
	}
	items := []sharedItem{}
	for _, link := range links {
		if link.PublicLink || link.UserID == d.User.ID || link.WorkspaceID != "personal" {
			continue
		}
		if authorizeWorkspaceShare(d.User, &link) != nil {
			continue
		}
		owner, err := state.UserForShareOwner(link)
		if err != nil {
			continue
		}
		items = append(items, sharedItem{Hash: share.PresentedHash(&link), Name: filepath.Base(link.Path), Owner: owner.AccountName()})
	}
	return RenderJSON(w, r, items)
}

// Recheck after receiving an upload body, while its bytes are still staged.
func recheckWorkspaceUpload(w http.ResponseWriter, r *http.Request, d *Context) error {
	if !state.WorkspacesEnabled() {
		return nil
	}
	fresh := &Context{}
	if status, err := withUserHelper(nil)(w, r, fresh); err != nil || status != http.StatusOK {
		return workspaces.ErrForbidden
	}
	var caps users.SourceFilePermissions
	if d.Share.Hash != "" {
		link, err := state.GetShare(d.Share.Hash)
		if err != nil {
			return workspaces.ErrForbidden
		}
		if err = authorizeWorkspaceShare(fresh.User, &link); err != nil {
			return err
		}
		caps = link.FilePermissions()
	} else {
		u, err := scopedWorkspaceUser(fresh.User, workspaceID(r))
		if err != nil {
			return err
		}
		source, _, err := state.WorkspaceSource()
		if err != nil {
			return err
		}
		caps, _ = u.FilePermsForSourcePath(source)
	}
	if r.URL.Query().Get("override") == "true" {
		if !caps.Modify {
			return workspaces.ErrForbidden
		}
	} else if !caps.Create {
		return workspaces.ErrForbidden
	}
	return nil
}
