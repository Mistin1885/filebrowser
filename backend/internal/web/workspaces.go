package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/transcoding"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type workspaceView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Source string `json:"source"`
}

func workspaceSource() (string, string, error) {
	path := os.Getenv("FILEBROWSER_WORKSPACE_SOURCE")
	source, ok := settings.Config.Server.SourceMap[path]
	if !ok {
		return "", "", fmt.Errorf("FILEBROWSER_WORKSPACE_SOURCE must match a configured source path")
	}
	return source.Path, source.Name, nil
}
func workspaceID(r *http.Request) string {
	id := r.URL.Query().Get("workspace")
	if id == "" {
		return "personal"
	}
	return id
}
func workspaceScope(u *users.User, id string) (string, string, error) {
	if u == nil || u.ID == 0 || u.Username == "anonymous" {
		return "", "", workspaces.ErrForbidden
	}
	if id == "personal" {
		return "/personal/" + strconv.FormatUint(u.ID, 10), workspaces.Manager, nil
	}
	if !strings.HasPrefix(id, "team-") {
		return "", "", workspaces.ErrForbidden
	}
	group := strings.TrimPrefix(id, "team-")
	if n, err := strconv.ParseUint(group, 10, 64); err != nil || n == 0 || strconv.FormatUint(n, 10) != group {
		return "", "", workspaces.ErrForbidden
	}
	store, err := state.Workspaces()
	if err != nil {
		return "", "", err
	}
	// Administrative access is explicit and still bounded to this one team root.
	groups, err := store.Groups(u.ID, u.Permissions.Admin, false)
	if err != nil {
		return "", "", err
	}
	for _, g := range groups {
		if g.ID == group {
			return "/teams/" + group, g.Role, nil
		}
	}
	return "", "", workspaces.ErrForbidden
}

// ensureWorkspaceRoot never adopts symlinked managed directories. File operations
// additionally use FileBrowser's real-path/scoped filesystem checks.
func ensureWorkspaceRoot(source, scope string) error {
	current := source
	for _, part := range strings.Split(strings.Trim(scope, "/"), "/") {
		current = filepath.Join(current, part)
		if err := os.Mkdir(current, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		st, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("workspace root must be a real directory")
		}
	}
	return nil
}
func scopedWorkspaceUser(original *users.User, id string) (*users.User, error) {
	scope, role, err := workspaceScope(original, id)
	if err != nil {
		return nil, err
	}
	source, _, err := workspaceSource()
	if err != nil {
		return nil, err
	}
	if err = ensureWorkspaceRoot(source, scope); err != nil {
		return nil, err
	}
	u := *original // never mutate cached users or the source configuration
	// Workspace grants replace legacy per-user source scopes in this opt-in mode.
	// Source read-only policy and path access rules still restrict every operation;
	// named API tokens retain their independently intersected global capabilities.
	perms := users.SourceFilePermissions{View: true, Download: true, Create: role != workspaces.Viewer, Modify: role != workspaces.Viewer, Delete: role != workspaces.Viewer, Configured: true}
	if settings.Config.Server.SourceMap[source].Config.ReadOnly {
		perms.Create = false
		perms.Modify = false
		perms.Delete = false
	}
	u.BackendScopes = []users.BackendScope{{Path: source, Scope: scope, Permissions: perms}}
	users.SyncBackendSourcePermissionsMap(&u)
	u.FrontendScopes = u.GetFrontendScopes()
	u.TeamSpaces = true
	store, err := state.Workspaces()
	if err != nil {
		return nil, err
	}
	groups, err := store.Groups(u.ID, false, true)
	if err != nil {
		return nil, err
	}
	u.SpaceManager = len(groups) > 0
	return &u, nil
}

// Runs after every authentication method, including API tokens and WebDAV.
// A workspace is request-local; it is never a process-global or cookie selection.
func withWorkspaceScope(fn handleFunc) handleFunc {
	if fn == nil {
		return nil
	}
	return func(w http.ResponseWriter, r *http.Request, d *requestContext) (int, error) {
		if !state.WorkspacesEnabled() {
			return fn(w, r, d)
		}
		path := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, settings.Config.Http.BaseURL), "/")
		path = strings.TrimPrefix(path, "api/")
		if strings.HasPrefix(path, "media/transcode/sessions/") && r.PathValue("id") != "" {
			mgr, err := transcodeManager()
			if err != nil {
				return http.StatusForbidden, err
			}
			session, err := mgr.SessionForUser(d.User.Username, r.PathValue("id"))
			if err != nil || session.WorkspaceID == "" {
				return http.StatusForbidden, workspaces.ErrForbidden
			}
			u, err := scopedWorkspaceUser(d.User, session.WorkspaceID)
			if err != nil {
				return http.StatusForbidden, err
			}
			d.User = u
			if _, _, status, err := resolveTranscodeFile(d, session.Source, session.Path); err != nil {
				return status, err
			}
			return fn(w, r, d)
		}
		// Management handlers must see the original administrator/account permissions.
		// Their own authorization remains in force; only file-bearing routes are scoped.
		fileRoute := strings.HasPrefix(path, "dav/") || strings.HasPrefix(path, "resources") || strings.HasPrefix(path, "raw") || strings.HasPrefix(path, "media/") || strings.HasPrefix(path, "tools/") || strings.HasPrefix(path, "events") || strings.HasPrefix(path, "share") || strings.HasPrefix(path, "office") || strings.HasPrefix(path, "onlyoffice") || strings.HasPrefix(path, "wopi") || strings.HasPrefix(path, "settings/source") || (strings.HasPrefix(path, "users") && r.Method == http.MethodGet && r.URL.Query().Get("username") == "self")
		if fileRoute {
			u, err := scopedWorkspaceUser(d.User, workspaceID(r))
			if err != nil && path == "users" && r.URL.Query().Get("username") == "self" {
				u, err = scopedWorkspaceUser(d.User, "personal")
			}
			if err != nil {
				return http.StatusForbidden, err
			}
			d.User = u
		}
		return fn(w, r, d)
	}
}

func workspaceListHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !state.WorkspacesEnabled() {
		return RenderJSON(w, r, map[string]any{"enabled": false, "spaces": []workspaceView{}})
	}
	store, err := state.Workspaces()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	_, source, err := workspaceSource()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	groups, err := store.Groups(d.User.ID, d.User.Permissions.Admin, false)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	spaces := []workspaceView{{ID: "personal", Name: "My Files", Role: workspaces.Manager, Source: source}}
	for _, g := range groups {
		spaces = append(spaces, workspaceView{ID: "team-" + g.ID, Name: g.Name, Role: g.Role, Source: source})
	}
	return RenderJSON(w, r, map[string]any{"enabled": true, "spaces": spaces})
}
func workspaceManagementHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	store, err := state.Workspaces()
	if err != nil {
		return http.StatusNotFound, err
	}
	admin := d.User.Permissions.Admin
	if r.Method == http.MethodPut {
		var g workspaces.Group
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&g); err != nil {
			return http.StatusBadRequest, err
		}
		g, err = store.Save(d.User.ID, admin, g)
		if errors.Is(err, workspaces.ErrForbidden) {
			return http.StatusForbidden, err
		}
		if errors.Is(err, workspaces.ErrConflict) {
			return http.StatusConflict, err
		}
		if err != nil {
			return http.StatusBadRequest, fmt.Errorf("could not save group: %w", err)
		}
		return RenderJSON(w, r, g)
	}
	groups, err := store.Groups(d.User.ID, admin, true)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	if !admin && len(groups) == 0 {
		return http.StatusForbidden, workspaces.ErrForbidden
	}
	accounts := []workspaces.Member{}
	displayNames := make(map[uint64]string)
	if admin {
		all, err := state.GetAllUsers()
		if err != nil {
			return http.StatusInternalServerError, err
		}
		for _, u := range all {
			displayNames[u.ID] = u.GitHubDisplayName()
			accounts = append(accounts, workspaces.Member{
				UserID: u.ID, Username: u.Username, DisplayName: displayNames[u.ID],
			})
		}
	}
	for i := range groups {
		for j := range groups[i].Members {
			member := &groups[i].Members[j]
			displayName, ok := displayNames[member.UserID]
			if !ok {
				if account, err := state.GetUserByID(member.UserID); err == nil {
					displayName = account.GitHubDisplayName()
				}
				displayNames[member.UserID] = displayName
			}
			member.DisplayName = displayName
		}
	}
	return RenderJSON(w, r, map[string]any{"admin": admin, "groups": groups, "users": accounts})
}

func workspaceTrashHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !state.WorkspacesEnabled() {
		return http.StatusNotFound, nil
	}
	u, err := scopedWorkspaceUser(d.User, workspaceID(r))
	if err != nil {
		return http.StatusForbidden, err
	}
	source, _, err := workspaceSource()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	scope, _, err := workspaceScope(u, workspaceID(r))
	if err != nil {
		return http.StatusForbidden, err
	}
	perms, _ := u.FilePermsForSourcePath(source)
	if !perms.View {
		return http.StatusForbidden, workspaces.ErrForbidden
	}
	if r.Method == http.MethodPost {
		if !perms.Create || !perms.Modify {
			return http.StatusForbidden, workspaces.ErrForbidden
		}
		var req struct {
			ID string `json:"id"`
		}
		if err = json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
			return http.StatusBadRequest, err
		}
		path, err := workspaces.Restore(source, scope, req.ID)
		if errors.Is(err, workspaces.ErrConflict) {
			return http.StatusConflict, err
		}
		if err != nil {
			return http.StatusBadRequest, err
		}
		// Refresh the containing directory so a restored item appears immediately.
		if err = files.RefreshIndex(source, filepath.Join(scope, filepath.Dir(path)), true, true); err != nil {
			return http.StatusInternalServerError, fmt.Errorf("file restored, but index refresh failed: %w", err)
		}
		return RenderJSON(w, r, map[string]string{"path": path})
	}
	entries, err := workspaces.TrashList(source, scope)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	return RenderJSON(w, r, entries)
}

func filterWorkspaceTranscodes(snap *transcoding.SnapshotResponse, u *users.User) {
	if !state.WorkspacesEnabled() {
		return
	}
	visible := make([]transcoding.SessionInfo, 0)
	for _, session := range snap.Sessions {
		if session.Username != u.Username || session.WorkspaceID == "" {
			continue
		}
		if _, _, err := workspaceScope(u, session.WorkspaceID); err == nil {
			visible = append(visible, session)
		}
	}
	snap.Sessions = visible
}
