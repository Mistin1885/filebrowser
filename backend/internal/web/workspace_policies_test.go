package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func TestWorkspacePoliciesUseRealPathsAndEnforcement(t *testing.T) {
	root, manager, viewer, outsider, team := workspaceFixture(t)
	admin := *manager
	admin.Permissions.Admin = true
	teamRoot := "/teams/" + team.ID
	managerRoot := fmt.Sprintf("/personal/%d", manager.ID)
	viewerRoot := fmt.Sprintf("/personal/%d", viewer.ID)

	call := func(fn handleFunc, method, query, body string, actor *users.User, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/test?"+query, strings.NewReader(body))
		status, err := fn(w, r, &Context{User: actor})
		if status != want {
			t.Fatalf("%s %s = %d, want %d (%v)", method, query, status, want, err)
		}
		return w
	}
	quotaBody := func(path string, limit int64) string {
		return fmt.Sprintf(`{"source":"Files","path":%q,"limitBytes":%d,"meter":"accounted"}`, path, limit)
	}
	if _, err := state.CreateFolderQuota(root, "/", 0, 200, quota.MeterAccounted); err != nil {
		t.Fatal(err)
	}
	// The right-click editor uses the current workspace; settings use an explicit,
	// different space while the administrator is browsing My Files.
	call(quotasPostHandler, "POST", "workspace=team-"+team.ID, quotaBody("/", 10), &admin, http.StatusOK)
	call(quotasPostHandler, "POST", "workspace=personal", quotaBody("/", 20), &admin, http.StatusOK)
	explicitPersonal := "workspace=personal&space=" + url.QueryEscape(strings.TrimPrefix(viewerRoot, "/"))
	call(quotasPostHandler, "POST", explicitPersonal, quotaBody("/", 30), &admin, http.StatusOK)
	call(quotasPostHandler, "POST", explicitPersonal, quotaBody("/", 99), &admin, http.StatusBadRequest)

	for _, item := range []struct {
		path  string
		limit int64
	}{{"/", 200}, {managerRoot, 20}, {viewerRoot, 30}, {teamRoot, 10}} {
		q, err := state.GetFolderQuotaByPath(root, item.path)
		if err != nil || q.LimitBytes != item.limit || q.UserID != 0 {
			t.Fatalf("%s quota = %+v, %v", item.path, q, err)
		}
	}

	checks := state.BuildReserveChecks(manager, "Files", root, teamRoot+"/one.txt", "", 0, 7)
	secondUpload := state.BuildReserveChecks(viewer, "Files", root, teamRoot+"/two.txt", "", 0, 4)
	if err := state.ReserveQuota("team-first", checks); err != nil {
		t.Fatal(err)
	}
	if err := state.CommitQuota("team-first", 7); err != nil {
		t.Fatal(err)
	}
	if err := state.ReserveQuota("team-second", secondUpload); err == nil {
		t.Fatal("another user got a separate team quota")
	}
	checks = state.BuildReserveChecks(viewer, "Files", root, viewerRoot+"/two.txt", "", 0, 4)
	if err := state.ReserveQuota("viewer-personal", checks); err != nil {
		t.Fatalf("team quota affected personal data: %v", err)
	}
	state.ReleaseQuota("viewer-personal")
	checks = state.BuildReserveChecks(viewer, "Files", root, teamRoot+"0/other.txt", "", 0, 20)
	if len(checks) != 1 || checks[0].LimitBytes != 200 {
		t.Fatalf("team quota matched a sibling prefix: %+v", checks)
	}

	if err := ensureWorkspaceRoot(root, teamRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, teamRoot, "secret"), 0750); err != nil {
		t.Fatal(err)
	}
	explicitTeam := "workspace=personal&space=" + url.QueryEscape(strings.TrimPrefix(teamRoot, "/"))
	aclQuery := explicitTeam + "&source=Files&path=/secret"
	deny := fmt.Sprintf(`{"allow":false,"ruleCategory":"user","value":%q}`, viewer.Username)
	call(accessPostHandler, "POST", aclQuery, deny, &admin, http.StatusOK)
	w := call(accessGetHandler, "GET", aclQuery, "", &admin, http.StatusOK)
	if !strings.Contains(w.Body.String(), `"actualPath":"`+teamRoot+`/secret"`) {
		t.Fatalf("incorrect ACL target: %s", w.Body)
	}
	allowed := func(indexPath string, user *users.User) bool {
		return state.AccessPermitted(root, utils.IndexPathFromNormalized(indexPath, false), user.Username)
	}
	if allowed(teamRoot+"/secret/file.txt", viewer) ||
		!allowed(teamRoot+"/public/file.txt", viewer) ||
		!allowed(viewerRoot+"/secret/file.txt", viewer) ||
		!allowed(teamRoot+"/secret/file.txt", manager) {
		t.Fatal("ACL affected the wrong principal or path")
	}
	call(accessPostHandler, "POST", explicitTeam+"&source=Files&path=/../secret", deny, &admin, http.StatusBadRequest)
	call(accessPatchHandler, "PATCH", explicitTeam, `{"source":"Files","oldPath":"/secret","newPath":"/../secret"}`, &admin, http.StatusBadRequest)
	call(quotasPostHandler, "POST", explicitTeam, quotaBody("/../../secret", 5), &admin, http.StatusBadRequest)
	if _, err := scopedWorkspaceUser(outsider, "team-"+team.ID); err == nil {
		t.Fatal("scoped access rule granted team membership")
	}
	call(workspacePoliciesHandler, "GET", explicitTeam, "", viewer, http.StatusForbidden)
	w = call(workspacePoliciesHandler, "GET", explicitTeam, "", &admin, http.StatusOK)
	var report struct {
		ActualPath string
		Entries    []workspacePolicyEntry
	}
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.ActualPath != teamRoot || len(report.Entries) != 3 ||
		report.Entries[0].ActualPath != "/" || !report.Entries[0].Inherited ||
		report.Entries[1].Path != "/" || report.Entries[1].Quotas[0].UsedBytes != 7 ||
		report.Entries[2].Path != "/secret" || report.Entries[2].Access == nil {
		t.Fatalf("unexpected policy report: %s", w.Body)
	}
	call(quotasPatchHandler, "PATCH", explicitTeam, quotaBody("/", 11), &admin, http.StatusOK)
	call(quotasDeleteHandler, "DELETE", explicitTeam+"&source=Files&path=/", "", &admin, http.StatusNoContent)
	if q, err := state.GetFolderQuotaByPath(root, "/"); err != nil || q.LimitBytes != 200 {
		t.Fatalf("workspace changes modified the source root: %+v, %v", q, err)
	}
}

func TestWorkspaceQuotaDoesNotIgnoreExistingData(t *testing.T) {
	root, manager, _, _, team := workspaceFixture(t)
	manager.Permissions.Admin = true
	teamRoot := "/teams/" + team.ID
	if err := ensureWorkspaceRoot(root, teamRoot); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, teamRoot, "reports")
	if err := os.Mkdir(dir, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(root, teamRoot, "alias")); err != nil {
		t.Fatal(err)
	}
	idx := indexing.GetIndex("Files")
	idx.Config.ResolvedRules.IndexingDisabled = false

	create := func(path, meter string, want int) {
		t.Helper()
		body := fmt.Sprintf(`{"source":"Files","path":%q,"limitBytes":10,"meter":%q}`, path, meter)
		r := httptest.NewRequest("POST", "/api/quotas?workspace=team-"+team.ID, strings.NewReader(body))
		status, err := quotasPostHandler(httptest.NewRecorder(), r, &Context{User: manager})
		if status != want {
			t.Fatalf("%s %s = %d, want %d: %v", path, meter, status, want, err)
		}
	}
	create("/reports", "accounted", http.StatusBadRequest)
	create("/reports", "index_size", http.StatusBadRequest)
	create("/alias", "index_size", http.StatusBadRequest)
	idx.SetFolderSize(teamRoot+"/reports/", 8)
	create("/reports", "index_size", http.StatusOK)
	checks := state.BuildReserveChecks(manager, "Files", root, teamRoot+"/reports/new.txt", "", 0, 3)
	if err := state.ReserveQuota("indexed-workspace", checks); err == nil {
		t.Fatal("indexed quota ignored 8 existing bytes")
	}
}
