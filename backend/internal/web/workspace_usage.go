package web

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
)

type usageRow struct {
	ID       string                `json:"id"`
	Name     string                `json:"name"`
	Kind     string                `json:"kind"`
	Archived bool                  `json:"archived"`
	Orphan   bool                  `json:"orphan"`
	Pending  bool                  `json:"pending,omitempty"`
	Files    *workspaces.UsageNode `json:"files"`
	Trash    *workspaces.UsageNode `json:"trash,omitempty"`
}

func usageShallow(n *workspaces.UsageNode) *workspaces.UsageNode {
	copy := *n
	copy.Children = nil
	return &copy
}
func usageAdd(total, n *workspaces.UsageNode) {
	total.Bytes += n.Bytes
	total.Allocated += n.Allocated
	total.Files += n.Files
	total.Estimated = total.Estimated || n.Estimated
	total.Incomplete = total.Incomplete || n.Incomplete
}
func workspaceUsageHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if d.User == nil || !d.User.Permissions.Admin {
		return http.StatusForbidden, workspaces.ErrForbidden
	}
	store, err := state.Workspaces()
	if err != nil {
		return http.StatusNotFound, err
	}
	source, _, err := state.WorkspaceSource()
	if err != nil {
		return http.StatusServiceUnavailable, err
	}
	service := store.StartUsage(source)
	if r.Method == http.MethodPost {
		service.Refresh()
		return RenderJSON(w, r, map[string]bool{"running": true})
	}
	status := service.Status()
	snap := status.Snapshot
	if snap == nil {
		snap = &workspaces.UsageSnapshot{}
	}
	q := r.URL.Query()
	kind := q.Get("kind")
	if kind == "" {
		kind = "personal"
	}
	if kind != "personal" && kind != "teams" {
		return http.StatusBadRequest, fmt.Errorf("invalid usage category")
	}
	metric := q.Get("metric")
	if metric == "" {
		metric = "allocated"
	}
	if metric != "allocated" && metric != "bytes" {
		return http.StatusBadRequest, fmt.Errorf("invalid usage metric")
	}
	sortBy := q.Get("sort")
	if sortBy == "" {
		sortBy = "size"
	}
	if sortBy != "size" && sortBy != "name" && sortBy != "files" {
		return http.StatusBadRequest, fmt.Errorf("invalid usage sort")
	}
	page := 1
	if v := q.Get("page"); v != "" {
		page, err = strconv.Atoi(v)
		if err != nil || page < 1 || page > 1000000 {
			return http.StatusBadRequest, fmt.Errorf("invalid page")
		}
	}
	catalog, err := store.UsageCatalog()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	for _, measured := range snap.Spaces {
		space := catalog[measured.ID]
		if space == nil {
			orphan := *measured
			orphan.Orphan = true
			catalog[orphan.ID] = &orphan
			continue
		}
		space.Files, space.Trash = measured.Files, measured.Trash
	}

	accounts, err := state.GetAllUsers()
	if err != nil {
		return http.StatusInternalServerError, err
	}
	for _, account := range accounts {
		if space := catalog["personal/"+strconv.FormatUint(account.ID, 10)]; space != nil {
			space.Name = account.AccountName()
		}
	}
	for _, space := range catalog {
		if space.Kind == "personal" && space.Orphan {
			space.Name = space.ID
		}
	}
	totals := map[string]*workspaces.UsageNode{"personal": {}, "teams": {}, "trash": {}}
	rows := []usageRow{}
	pending := false
	for _, space := range catalog {
		row := usageRow{ID: space.ID, Name: space.Name, Kind: space.Kind, Archived: space.Archived, Orphan: space.Orphan}
		if space.Files == nil {
			pending = true
			row.Pending = true
			row.Files = &workspaces.UsageNode{}
		} else {
			usageAdd(totals[space.Kind], space.Files)
			usageAdd(totals["trash"], space.Trash)
			row.Files, row.Trash = usageShallow(space.Files), usageShallow(space.Trash)
		}
		if space.Kind == kind {
			rows = append(rows, row)
		}
	}
	if pending && !status.Failed && !status.Running {
		service.Refresh()
	}
	response := map[string]interface{}{"ready": true, "running": status.Running || (pending && !status.Failed), "failed": status.Failed, "incomplete": snap.Incomplete, "totals": totals, "diskTotal": snap.DiskTotal, "diskFree": snap.DiskFree, "diskKnown": snap.DiskKnown}
	if !snap.At.IsZero() {
		response["at"] = snap.At
	}
	if id := q.Get("space"); id != "" {
		selected := catalog[id]
		if selected == nil {
			return http.StatusNotFound, fmt.Errorf("space not found in snapshot")
		}
		area := q.Get("area")
		if area == "" {
			area = "files"
		}
		if area != "files" && area != "trash" {
			return http.StatusBadRequest, fmt.Errorf("invalid usage area")
		}
		response["spaceName"] = selected.Name
		response["spaceOrphan"] = selected.Orphan
		rows = []usageRow{}
		if selected.Files == nil {
			response["spacePending"] = true
		} else {
			root := selected.Files
			if area == "trash" {
				root = selected.Trash
			}
			node := workspaces.UsageLookup(root, q.Get("path"))
			if node == nil || node.Kind != "folder" {
				return http.StatusNotFound, fmt.Errorf("folder not found in snapshot")
			}
			response["folder"] = usageShallow(node)
			for _, child := range node.Children {
				rows = append(rows, usageRow{ID: child.Path, Name: child.Name, Kind: child.Kind, Files: usageShallow(child)})
			}
		}
	}
	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	filtered := rows[:0]
	for _, row := range rows {
		if strings.Contains(strings.ToLower(row.Name), search) {
			filtered = append(filtered, row)
		}
	}
	rows = filtered
	amount := func(row usageRow) int64 {
		if sortBy == "files" {
			return row.Files.Files
		}
		v := row.Files.Allocated
		if metric == "bytes" {
			v = row.Files.Bytes
		}
		if row.Trash != nil {
			if metric == "bytes" {
				v += row.Trash.Bytes
			} else {
				v += row.Trash.Allocated
			}
		}
		return v
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if sortBy != "name" && amount(rows[i]) != amount(rows[j]) {
			return amount(rows[i]) > amount(rows[j])
		}
		left, right := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		if left == right {
			return rows[i].ID < rows[j].ID
		}
		return left < right
	})
	total := len(rows)
	pages := (total + 19) / 20
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		page = pages
	}
	start := (page - 1) * 20
	end := min(start+20, total)
	response["rows"] = rows[start:end]
	response["total"] = total
	response["page"] = page
	response["pages"] = pages
	return RenderJSON(w, r, response)
}

func workspacePersonalDefaultQuotaHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !state.WorkspacesEnabled() {
		return http.StatusNotFound, nil
	}
	if d.User == nil || !d.User.Permissions.Admin {
		return http.StatusForbidden, workspaces.ErrForbidden
	}
	var limit int64
	if r.Method == http.MethodPut {
		var body struct {
			LimitBytes *int64 `json:"limitBytes"`
		}
		if err := decodeJSON(r, &body); err != nil {
			return http.StatusBadRequest, err
		}
		if body.LimitBytes == nil || *body.LimitBytes < 0 {
			return http.StatusBadRequest, fmt.Errorf("limitBytes must be a non-negative integer")
		}
		limit = *body.LimitBytes
		if limit > 0 {
			if _, _, err := state.WorkspaceSource(); err != nil {
				return http.StatusServiceUnavailable, err
			}
		}
		if err := state.SavePersonalDefaultQuotaBytes(limit); err != nil {
			return http.StatusInternalServerError, err
		}
	} else {
		var err error
		limit, err = state.PersonalDefaultQuotaBytes()
		if err != nil {
			return http.StatusInternalServerError, err
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return RenderJSON(w, r, map[string]int64{"limitBytes": limit})
}

type workspaceCapacityResponse struct {
	UsedBytes  *int64  `json:"usedBytes,omitempty"`
	LimitBytes *int64  `json:"limitBytes,omitempty"`
	DiskTotal  *uint64 `json:"diskTotal,omitempty"`
}

func workspaceCapacityHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	if !state.WorkspacesEnabled() {
		return http.StatusNotFound, nil
	}
	scope, _, err := workspaceScope(d.User, workspaceID(r))
	if errors.Is(err, workspaces.ErrForbidden) {
		return http.StatusForbidden, err
	}
	if err != nil {
		return http.StatusInternalServerError, err
	}
	source, name, err := state.WorkspaceSource()
	if err != nil {
		return http.StatusServiceUnavailable, err
	}
	if err = ensureWorkspaceRoot(source, scope); err != nil {
		return http.StatusServiceUnavailable, errors.New("workspace storage is unavailable")
	}
	response := workspaceCapacityResponse{}
	// A space meter represents the shared policy at its root. Ancestor,
	// subfolder and per-user quotas still apply independently to uploads.
	if folderQuota, err := state.GetFolderQuotaByPath(source, scope); err == nil {
		response.LimitBytes = &folderQuota.LimitBytes
		if folderQuota.Meter == quota.MeterAccounted {
			used, _ := state.GetQuotaCounterSnapshot(folderQuota.ID)
			response.UsedBytes = &used
		}
	} else if total, known := workspaces.SpaceDiskTotal(source, scope); known {
		response.DiskTotal = &total
	}
	if response.UsedBytes == nil {
		response.UsedBytes = workspaceFileBytes(source, name, scope)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	return RenderJSON(w, r, response)
}

// Use logical file lengths. Allocated blocks are a separate admin metric.
func workspaceFileBytes(source, name, scope string) *int64 {
	if quota.IndexingEnabled(name) {
		if used, ok := state.IndexedPathBytes(name, scope, true); ok {
			return &used
		}
	}
	store, err := state.Workspaces()
	if err != nil {
		return nil
	}
	snapshot := store.StartUsage(source).Status().Snapshot
	if snapshot == nil {
		return nil
	}
	id := strings.TrimPrefix(scope, "/")
	for _, space := range snapshot.Spaces {
		if space.ID == id && space.Files != nil && !space.Files.Incomplete {
			return &space.Files.Bytes
		}
	}
	return nil
}
