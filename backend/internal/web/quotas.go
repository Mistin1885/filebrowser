package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type folderQuotaResponse struct {
	workspacePolicyPath
	DisplayName       string `json:"displayName,omitempty"`
	Username          string `json:"username,omitempty"`
	UnavailableOwner  bool   `json:"unavailableOwner,omitempty"`
	Source            string `json:"source"`
	Path              string `json:"path"`
	LimitBytes        int64  `json:"limitBytes"`
	UsedBytes         int64  `json:"usedBytes,omitempty"`
	ReservedBytes     int64  `json:"reservedBytes,omitempty"`
	Meter             string `json:"meter,omitempty"`
	ConfiguredMeter   string `json:"configuredMeter,omitempty"`
	EffectiveMeter    string `json:"effectiveMeter,omitempty"`
	MeasurementStatus string `json:"measurementStatus,omitempty"`
}

type scopeQuotaResponse struct {
	QuotaKind         string `json:"quotaKind"`
	LimitBytes        int64  `json:"limitBytes"`
	UsedBytes         int64  `json:"usedBytes"`
	ReservedBytes     int64  `json:"reservedBytes"`
	Meter             string `json:"meter,omitempty"`
	ConfiguredMeter   string `json:"configuredMeter,omitempty"`
	EffectiveMeter    string `json:"effectiveMeter,omitempty"`
	MeasurementStatus string `json:"measurementStatus,omitempty"`
}

// folderQuotaCreateBody is the POST /quotas request body.
type folderQuotaCreateBody struct {
	Source     string `json:"source"`
	Path       string `json:"path"`
	Username   string `json:"username"`
	LimitBytes int64  `json:"limitBytes"`
	Meter      string `json:"meter"`
}

// folderQuotaPatchBody is the PATCH /quotas request body.
// Username sets a new owner binding when present; locate the quota with the username query param.
type folderQuotaPatchBody struct {
	Source     string  `json:"source"`
	Path       string  `json:"path"`
	Username   *string `json:"username"`
	LimitBytes *int64  `json:"limitBytes"`
	Meter      *string `json:"meter"`
}

func quotaClientPathFromIndex(userScope, indexPath string) string {
	indexPath = strings.TrimSuffix(indexPath, "/")
	userScope = strings.TrimRight(userScope, "/")
	if indexPath == "" || indexPath == "/" {
		return "/"
	}
	if userScope == "" || userScope == "/" {
		return indexPath
	}
	if policyContains(userScope, indexPath) {
		rest := strings.TrimPrefix(indexPath, userScope)
		if rest == "" {
			return "/"
		}
		return rest
	}
	return indexPath
}

type folderQuotaTarget struct {
	sourcePath string
	userScope  string
	relative   string
	actual     string
	workspace  *workspacePolicyScope
}

func resolveFolderQuotaTarget(r *http.Request, actor *users.User, source, path string) (folderQuotaTarget, int, error) {
	var target folderQuotaTarget
	sourceInfo, ok := settings.Config.Server.NameToSource[source]
	if !ok {
		return target, http.StatusBadRequest, fmt.Errorf("invalid source")
	}
	target.sourcePath = sourceInfo.Path
	scope, status, err := resolveWorkspacePolicyScope(r, actor, source)
	if err != nil {
		return target, status, err
	}
	target.workspace = scope
	if scope != nil {
		target.userScope = scope.root
		target.actual, status, err = scope.indexPath(path)
		if err != nil {
			return target, status, err
		}
		if path != "" {
			target.relative = quotaClientPathFromIndex(scope.root, target.actual)
		}
		return target, 0, nil
	}
	target.userScope, err = actor.GetScopeForSourceName(source)
	if err != nil {
		return target, http.StatusForbidden, err
	}
	if path != "" {
		target.relative, err = utils.SanitizePath(path)
		if err != nil {
			return target, http.StatusBadRequest, err
		}
		target.actual = utils.JoinScopedIndexPath(target.userScope, target.relative)
	}
	return target, 0, nil
}

func (target folderQuotaTarget) response(q quota.FolderQuota, source string) folderQuotaResponse {
	relative := target.relative
	if relative == "" {
		relative = quotaClientPathFromIndex(target.userScope, q.Path)
	}
	result := folderQuotaToResponse(q, source, relative)
	result.workspacePolicyPath = target.workspace.metadata(q.Path)
	return result
}

func quotasGetHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	query := r.URL.Query()
	source := query.Get("source")
	target, status, err := resolveFolderQuotaTarget(r, d.User, source, query.Get("path"))
	if err != nil {
		return status, err
	}
	if target.relative != "" {
		userID, err := resolveFolderQuotaUserID(query.Get("username"), d.User)
		if err != nil {
			return ErrToStatus(err), err
		}
		q, err := state.GetFolderQuotaByPathAndUser(target.sourcePath, target.actual, userID)
		if err != nil {
			preview := state.FolderQuotaUsagePreview(source, target.actual)
			result := folderUsagePreviewResponse(source, target.relative, preview)
			result.workspacePolicyPath = target.workspace.metadata(target.actual)
			return RenderJSON(w, r, []folderQuotaResponse{result})
		}
		return RenderJSON(w, r, []folderQuotaResponse{target.response(*q, source)})
	}
	rows := state.ListFolderQuotasForSource(target.sourcePath)
	out := make([]folderQuotaResponse, 0, len(rows))
	for _, q := range rows {
		if target.workspace != nil && !policyContains(target.workspace.root, q.Path) {
			continue
		}
		out = append(out, target.response(q, source))
	}
	return RenderJSON(w, r, out)
}

func quotasPostHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	var body folderQuotaCreateBody
	if err := decodeJSON(r, &body); err != nil {
		return http.StatusBadRequest, err
	}
	if body.Path == "" {
		return http.StatusBadRequest, fmt.Errorf("path is required")
	}
	target, status, err := resolveFolderQuotaTarget(r, d.User, body.Source, body.Path)
	if err != nil {
		return status, err
	}
	userID, err := resolveFolderQuotaUserID(body.Username, d.User)
	if err != nil {
		return ErrToStatus(err), err
	}
	if target.workspace != nil {
		if err = target.workspace.validateQuota(target.sourcePath, target.actual, strings.TrimSpace(body.Meter)); err != nil {
			return http.StatusBadRequest, err
		}
	}
	q, err := state.CreateFolderQuota(target.sourcePath, target.actual, userID, body.LimitBytes, body.Meter)
	if err != nil {
		return http.StatusBadRequest, err
	}
	activity.RecordQuotaCreate(r, toActor(d), body.Source, target.actual, activity.QuotaFolderCreateChanges(*q))
	return RenderJSON(w, r, []folderQuotaResponse{target.response(*q, body.Source)})
}

func quotasPatchHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	var body folderQuotaPatchBody
	if err := decodeJSON(r, &body); err != nil {
		return http.StatusBadRequest, err
	}
	if body.Source == "" || body.Path == "" {
		return http.StatusBadRequest, fmt.Errorf("source and path are required")
	}
	target, status, err := resolveFolderQuotaTarget(r, d.User, body.Source, body.Path)
	if err != nil {
		return status, err
	}
	lookupUserID, err := resolveFolderQuotaUserID(r.URL.Query().Get("username"), d.User)
	if err != nil {
		return ErrToStatus(err), err
	}
	before, err := state.GetFolderQuotaByPathAndUser(target.sourcePath, target.actual, lookupUserID)
	if err != nil {
		return http.StatusNotFound, err
	}
	var limitBytes int64
	if body.LimitBytes != nil {
		limitBytes = *body.LimitBytes
		if limitBytes <= 0 {
			return http.StatusBadRequest, fmt.Errorf("limit must be positive")
		}
	}
	var meter string
	if body.Meter != nil {
		meter = strings.TrimSpace(*body.Meter)
	}
	if target.workspace != nil && meter != "" && meter != before.Meter {
		if err = target.workspace.validateQuota(target.sourcePath, target.actual, meter); err != nil {
			return http.StatusBadRequest, err
		}
	}
	var userIDPatch *uint64
	if body.Username != nil {
		uid, err := resolveFolderQuotaUserID(*body.Username, d.User)
		if err != nil {
			return ErrToStatus(err), err
		}
		userIDPatch = &uid
	}
	q, err := state.UpdateFolderQuota(before.ID, limitBytes, meter, userIDPatch)
	if err != nil {
		return http.StatusBadRequest, err
	}
	changes := activity.QuotaFolderUpdateChanges(*before, *q)
	if len(changes) > 0 {
		activity.RecordQuotaUpdate(r, toActor(d), body.Source, target.actual, changes)
	}
	return RenderJSON(w, r, []folderQuotaResponse{target.response(*q, body.Source)})
}

func quotasDeleteHandler(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
	query := r.URL.Query()
	source, path := query.Get("source"), query.Get("path")
	if source == "" || path == "" {
		return http.StatusBadRequest, fmt.Errorf("source and path are required")
	}
	target, status, err := resolveFolderQuotaTarget(r, d.User, source, path)
	if err != nil {
		return status, err
	}
	userID, err := resolveFolderQuotaUserID(query.Get("username"), d.User)
	if err != nil {
		return ErrToStatus(err), err
	}
	before, err := state.GetFolderQuotaByPathAndUser(target.sourcePath, target.actual, userID)
	if err != nil {
		return http.StatusNotFound, err
	}
	if err := state.DeleteFolderQuota(before.ID); err != nil {
		return http.StatusNotFound, err
	}
	activity.RecordQuotaDelete(r, toActor(d), source, target.actual, activity.QuotaFolderDeleteChanges(*before))
	return http.StatusNoContent, nil
}

func resolveFolderQuotaUserID(username string, actor *users.User) (uint64, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return 0, nil
	}
	if username != actor.Username && !actor.Permissions.Admin {
		return 0, fmt.Errorf("admin required")
	}
	u, err := state.GetUserByUsername(username)
	if err != nil {
		return 0, err
	}
	return u.ID, nil
}

func scopeQuotaToResponse(snap quota.Snapshot) scopeQuotaResponse {
	return scopeQuotaResponse{
		QuotaKind:         snap.Kind,
		LimitBytes:        snap.LimitBytes,
		UsedBytes:         snap.UsedBytes,
		ReservedBytes:     snap.ReservedBytes,
		Meter:             snap.Meter,
		ConfiguredMeter:   snap.ConfiguredMeter,
		EffectiveMeter:    snap.EffectiveMeter,
		MeasurementStatus: snap.MeasurementStatus,
	}
}

func decodeJSON(r *http.Request, dest interface{}) error {
	return json.NewDecoder(r.Body).Decode(dest)
}

func folderQuotaToResponse(q quota.FolderQuota, sourceName, clientPath string) folderQuotaResponse {
	snap := state.FolderQuotaSnapshot(q, sourceName)
	path := clientPath
	if path == "" {
		path = q.Path
	}
	return folderQuotaResponse{
		Source:            sourceName,
		Path:              path,
		LimitBytes:        q.LimitBytes,
		UsedBytes:         snap.UsedBytes,
		ReservedBytes:     snap.ReservedBytes,
		Meter:             snap.Meter,
		ConfiguredMeter:   snap.ConfiguredMeter,
		EffectiveMeter:    snap.EffectiveMeter,
		MeasurementStatus: snap.MeasurementStatus,
	}
}

func folderUsagePreviewResponse(sourceName, displayPath string, snap quota.Snapshot) folderQuotaResponse {
	return folderQuotaResponse{
		Source:            sourceName,
		Path:              displayPath,
		UsedBytes:         snap.UsedBytes,
		ReservedBytes:     snap.ReservedBytes,
		Meter:             snap.Meter,
		ConfiguredMeter:   snap.ConfiguredMeter,
		EffectiveMeter:    snap.EffectiveMeter,
		MeasurementStatus: snap.MeasurementStatus,
	}
}
