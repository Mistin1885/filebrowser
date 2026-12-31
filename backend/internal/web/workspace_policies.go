package web

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/access"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type workspacePolicyScope struct {
	source string
	root   string
	name   string
}

type workspacePolicyPath struct {
	PolicySpace string `json:"policySpace,omitempty"`
	ActualPath  string `json:"actualPath,omitempty"`
	SpaceName   string `json:"spaceName,omitempty"`
}

func resolveWorkspacePolicyScope(r *http.Request, actor *users.User, source string) (*workspacePolicyScope, int, error) {
	space := r.URL.Query().Get("space")
	if !state.WorkspacesEnabled() {
		if space != "" {
			return nil, http.StatusBadRequest, fmt.Errorf("workspaces are disabled")
		}
		return nil, 0, nil
	}
	_, managedSource, err := state.WorkspaceSource()
	if err != nil {
		return nil, http.StatusServiceUnavailable, err
	}
	if source != managedSource {
		if space != "" {
			return nil, http.StatusBadRequest, fmt.Errorf("invalid workspace source")
		}
		return nil, 0, nil
	}
	if actor == nil || !actor.Permissions.Admin {
		return nil, http.StatusForbidden, fmt.Errorf("administrator required")
	}
	if space == "" {
		root, _, err := workspaceScope(actor, workspaceID(r))
		if err != nil {
			return nil, http.StatusForbidden, err
		}
		space = strings.TrimPrefix(root, "/")
	}
	kind, rawID, ok := strings.Cut(space, "/")
	id, err := strconv.ParseUint(rawID, 10, 64)
	if !ok || err != nil || id == 0 || strconv.FormatUint(id, 10) != rawID {
		return nil, http.StatusBadRequest, fmt.Errorf("invalid space")
	}

	var name string
	switch kind {
	case "personal":
		user, err := state.GetUserByID(id)
		if err != nil {
			return nil, http.StatusNotFound, err
		}
		name = user.GitHubDisplayName()
		if name == "" {
			name = user.AccountName()
		}
		name = "My Files · " + name
	case "teams":
		store, err := state.Workspaces()
		if err != nil {
			return nil, http.StatusServiceUnavailable, err
		}
		group, err := store.UsageSpace(space)
		if err != nil {
			return nil, http.StatusInternalServerError, err
		}
		if group == nil {
			return nil, http.StatusNotFound, fmt.Errorf("team space not found")
		}
		name = group.Name
	default:
		return nil, http.StatusBadRequest, fmt.Errorf("invalid space")
	}
	return &workspacePolicyScope{source: source, root: "/" + space, name: name}, 0, nil
}

func policyContains(root, candidate string) bool {
	root = strings.TrimRight(root, "/")
	candidate = strings.TrimRight(candidate, "/")
	return candidate == root || strings.HasPrefix(candidate, root+"/")
}

func (s *workspacePolicyScope) indexPath(relative string) (string, int, error) {
	if s == nil || relative == "" {
		return relative, 0, nil
	}
	if strings.ContainsAny(relative, "\\\x00") {
		return "", http.StatusBadRequest, fmt.Errorf("invalid workspace path")
	}
	for _, segment := range strings.Split(relative, "/") {
		if segment == ".." {
			return "", http.StatusBadRequest, fmt.Errorf("invalid workspace path")
		}
	}
	return utils.JoinScopedIndexPath(s.root, relative), 0, nil
}

func (s *workspacePolicyScope) metadata(path string) workspacePolicyPath {
	if s == nil {
		return workspacePolicyPath{}
	}
	return workspacePolicyPath{PolicySpace: strings.TrimPrefix(s.root, "/"), ActualPath: path, SpaceName: s.name}
}

// A workspace quota is a directory policy. Validate every component without
// following symlinks, and check whether an unindexed directory has existing data.
func (s *workspacePolicyScope) quotaDirectory(sourcePath, indexPath string) (empty bool, err error) {
	root, err := os.OpenRoot(sourcePath)
	if err != nil {
		return false, err
	}
	defer root.Close()

	segments := strings.Split(strings.TrimPrefix(indexPath, "/"), "/")
	for i := range segments {
		relative := strings.Join(segments[:i+1], "/")
		info, err := root.Lstat(relative)
		if os.IsNotExist(err) && indexPath == s.root {
			// A registered user's or team's root may not have been opened yet.
			return true, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() {
			return false, fmt.Errorf("quota target must be a real directory")
		}
	}
	dir, err := root.Open(strings.TrimPrefix(indexPath, "/"))
	if err != nil {
		return false, err
	}
	defer dir.Close()
	names, err := dir.Readdirnames(1)
	if err != nil && err != io.EOF {
		return false, err
	}
	return len(names) == 0, nil
}

func (s *workspacePolicyScope) validateQuota(sourcePath, indexPath, meter string) error {
	empty, err := s.quotaDirectory(sourcePath, indexPath)
	if err != nil {
		return err
	}
	if !empty && meter == quota.MeterAccounted {
		return fmt.Errorf("accounted quotas must start on an empty folder; use indexed measurement for existing data")
	}
	if !empty && !quota.IndexSizeAvailable(s.source, indexPath) {
		return fmt.Errorf("indexed folder usage is unavailable; wait for indexing to finish before setting a quota")
	}
	return nil
}

type workspacePolicyEntry struct {
	Path       string                     `json:"path"`
	ActualPath string                     `json:"actualPath"`
	Inherited  bool                       `json:"inherited,omitempty"`
	Quotas     []folderQuotaResponse      `json:"quotas,omitempty"`
	Access     *access.FrontendAccessRule `json:"access,omitempty"`
}

func workspacePoliciesHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if d.User == nil || !d.User.Permissions.Admin {
		return http.StatusForbidden, fmt.Errorf("administrator required")
	}
	if r.URL.Query().Get("space") == "" {
		return http.StatusBadRequest, fmt.Errorf("space is required")
	}
	sourcePath, source, err := state.WorkspaceSource()
	if err != nil {
		return http.StatusServiceUnavailable, err
	}
	scope, status, err := resolveWorkspacePolicyScope(r, d.User, source)
	if err != nil {
		return status, err
	}

	entries := map[string]*workspacePolicyEntry{}
	entryAt := func(path string) *workspacePolicyEntry {
		path = "/" + strings.Trim(path, "/")
		inside := policyContains(scope.root, path)
		if !inside && !policyContains(path, scope.root) {
			return nil
		}
		entry := entries[path]
		if entry == nil {
			entry = &workspacePolicyEntry{ActualPath: path, Inherited: !inside}
			if inside {
				entry.Path = quotaClientPathFromIndex(scope.root, path)
			}
			entries[path] = entry
		}
		return entry
	}
	for _, q := range state.ListFolderQuotasForSource(sourcePath) {
		if entry := entryAt(q.Path); entry != nil {
			item := folderQuotaToResponse(q, source, entry.Path)
			if q.UserID != 0 {
				user, err := state.GetUserByID(q.UserID)
				if err == nil {
					item.Username = user.Username
					item.DisplayName = user.AccountName()
				} else {
					item.UnavailableOwner = true
				}
			}
			entry.Quotas = append(entry.Quotas, item)
		}
	}
	rules, err := state.GetAllRules(sourcePath)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	for path, rule := range rules {
		if entry := entryAt(path); entry != nil {
			entry.Access = &rule
		}
	}
	list := make([]*workspacePolicyEntry, 0, len(entries))
	for _, entry := range entries {
		sort.Slice(entry.Quotas, func(i, j int) bool { return entry.Quotas[i].Username < entry.Quotas[j].Username })
		list = append(list, entry)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ActualPath < list[j].ActualPath })

	return RenderJSON(w, r, struct {
		workspacePolicyPath
		Source            string                  `json:"source"`
		SourceDenyDefault bool                    `json:"sourceDenyDefault"`
		Entries           []*workspacePolicyEntry `json:"entries"`
	}{scope.metadata(scope.root), source, settings.Config.Server.SourceMap[sourcePath].Config.DenyByDefault, list})
}
