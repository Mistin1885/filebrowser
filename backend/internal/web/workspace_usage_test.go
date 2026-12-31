package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func TestUsageRejectsNonAdminBeforeAccessingStorage(t *testing.T) {
	for _, method := range []string{"GET", "POST"} {
		for _, user := range []*users.User{nil, {}, {FrontendUser: users.FrontendUser{SpaceManager: true}}} {
			status, _ := workspaceUsageHandler(httptest.NewRecorder(), httptest.NewRequest(method, "/workspaces/usage?space=personal/1&path=../", nil), &Context{User: user})
			if status != 403 {
				t.Fatalf("%s non-admin received %d", method, status)
			}
		}
	}
}

func TestUsageShowsNewAndRenamedTeamSpacesBeforeNextScan(t *testing.T) {
	root, admin, _, _, group := workspaceFixture(t)
	admin.Permissions.Admin = true
	store, err := state.Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	service := store.StartUsage(root)
	waitForSnapshot := func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for (service.Status().Running || service.Status().Snapshot == nil) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if status := service.Status(); status.Failed || status.Running || status.Snapshot == nil {
			t.Fatalf("usage scan did not complete: %+v", status)
		}
	}
	waitForSnapshot()
	group.Name = "Renamed team"
	if _, err = store.Save(admin.ID, true, group); err != nil {
		t.Fatal(err)
	}
	created, err := store.Save(admin.ID, true, workspaces.Group{Name: "Empty new team"})
	if err != nil {
		t.Fatal(err)
	}
	readTeams := func() []usageRow {
		t.Helper()
		w := httptest.NewRecorder()
		status, err := workspaceUsageHandler(w, httptest.NewRequest(http.MethodGet, "/workspaces/usage?kind=teams&sort=name", nil), &Context{User: admin})
		if status != http.StatusOK || err != nil {
			t.Fatal(status, err)
		}
		var body struct{ Rows []usageRow }
		if err = json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Rows) != 2 {
			t.Fatalf("unexpected teams: %+v", body.Rows)
		}
		return body.Rows
	}
	rows := readTeams()
	if rows[0].ID != "teams/"+created.ID || rows[0].Name != created.Name || !rows[0].Pending || rows[1].Name != group.Name {
		t.Fatalf("usage did not reconcile the current team catalog: %+v", rows)
	}
	waitForSnapshot()
	rows = readTeams()
	if rows[0].Pending || rows[0].Files.Files != 0 || rows[0].Files.Bytes != 0 {
		t.Fatalf("empty team was not measured after refresh: %+v", rows[0])
	}
}

func TestWorkspaceCapacityUsesExactSharedQuota(t *testing.T) {
	root, manager, member, outsider, group := workspaceFixture(t)
	teamScope := "/teams/" + group.ID
	personalScope := fmt.Sprintf("/personal/%d", member.ID)
	index := indexing.GetIndex("Files")
	index.Config.ResolvedRules.IndexingDisabled = false
	index.SetFolderSize(teamScope+"/", 4096)
	index.SetFolderSize(personalScope+"/", 1024)
	for _, policy := range []struct {
		path  string
		user  uint64
		limit int64
	}{
		{"/", 0, 5000},
		{teamScope, member.ID, 4500},
		{teamScope + "/restricted", 0, 512},
		{personalScope, 0, 2048},
	} {
		if _, err := state.CreateFolderQuota(root, policy.path, policy.user, policy.limit, quota.MeterIndexSize); err != nil {
			t.Fatal(err)
		}
	}

	team := "team-" + group.ID
	readWorkspaceCapacity(t, outsider, team, http.StatusForbidden)
	readWorkspaceCapacity(t, nil, "personal", http.StatusForbidden)
	if data := readWorkspaceCapacity(t, member, team, http.StatusOK); data.UsedBytes == nil || *data.UsedBytes != 4096 || data.LimitBytes != nil {
		t.Fatalf("space without a quota inherited an unrelated display limit: %+v", data)
	} else if total, known := workspaces.SpaceDiskTotal(root, teamScope); known && (data.DiskTotal == nil || *data.DiskTotal != total) {
		t.Fatalf("space without a quota did not show the volume total: %+v", data)
	}
	if _, err := state.CreateFolderQuota(root, teamScope, 0, 8192, quota.MeterIndexSize); err != nil {
		t.Fatal(err)
	}
	for _, user := range []*users.User{member, manager} {
		if data := readWorkspaceCapacity(t, user, team, http.StatusOK); data.UsedBytes == nil || *data.UsedBytes != 4096 || data.LimitBytes == nil || *data.LimitBytes != 8192 || data.DiskTotal != nil {
			t.Fatalf("wrong shared capacity for %s: %+v", user.Username, data)
		}
	}
	if data := readWorkspaceCapacity(t, member, "personal", http.StatusOK); data.UsedBytes == nil || *data.UsedBytes != 1024 || data.LimitBytes == nil || *data.LimitBytes != 2048 {
		t.Fatalf("wrong personal capacity: %+v", data)
	}
	if data := readWorkspaceCapacity(t, manager, "personal", http.StatusOK); data.LimitBytes != nil {
		t.Fatalf("another user's personal quota was visible: %+v", data)
	}
}

func TestWorkspaceCapacityKeepsAccountedQuotaUsage(t *testing.T) {
	root, manager, _, _, group := workspaceFixture(t)
	scope := "/teams/" + group.ID
	if _, err := state.CreateFolderQuota(root, scope, 0, 100, quota.MeterAccounted); err != nil {
		t.Fatal(err)
	}
	reservation := state.BuildReserveChecks(manager, "Files", root, scope+"/file.txt", "", 0, 25)
	if err := state.ReserveQuota("workspace-capacity", reservation); err != nil {
		t.Fatal(err)
	}
	if err := state.CommitQuota("workspace-capacity", 25); err != nil {
		t.Fatal(err)
	}
	// An accounted policy displays bytes charged to that policy, regardless of
	// whether a separate usage scan or index has been refreshed.
	index := indexing.GetIndex("Files")
	index.Config.ResolvedRules.IndexingDisabled = false
	index.SetFolderSize(scope+"/", 10)
	data := readWorkspaceCapacity(t, manager, "team-"+group.ID, http.StatusOK)
	if data.UsedBytes == nil || *data.UsedBytes != 25 || data.LimitBytes == nil || *data.LimitBytes != 100 {
		t.Fatalf("wrong accounted quota capacity: %+v", data)
	}
}

func readWorkspaceCapacity(t *testing.T, user *users.User, workspace string, wantStatus int) workspaceCapacityResponse {
	t.Helper()
	w := httptest.NewRecorder()
	status, err := workspaceCapacityHandler(w, httptest.NewRequest(http.MethodGet, "/workspaces/capacity?workspace="+workspace, nil), &Context{User: user})
	if status != wantStatus {
		t.Fatalf("capacity for %s: got %d, want %d (%v)", workspace, status, wantStatus, err)
	}
	var body workspaceCapacityResponse
	if status == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(w.Body.String(), `"diskFree"`) || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("capacity response exposed drive free space or was cacheable")
		}
	}
	return body
}

func TestPersonalDefaultQuotaOnlyAppliesOnAccountCreation(t *testing.T) {
	root, manager, member, _, _ := workspaceFixture(t)
	admin := *manager
	admin.Permissions.Admin = true

	call := func(method, data string, user *users.User, want int) int64 {
		t.Helper()
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/api/workspaces/usage/personal-default", strings.NewReader(data))
		status, err := workspacePersonalDefaultQuotaHandler(w, r, &Context{User: user})
		if status != want {
			t.Fatalf("%s default quota: got %d, want %d, %v", method, status, want, err)
		}
		result := map[string]int64{}
		if status == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result["limitBytes"]
	}
	createUser := func(name string) *users.User {
		t.Helper()
		user := &users.User{FrontendUser: users.FrontendUser{Username: name, LoginMethod: users.LoginMethodPassword}}
		if err := state.CreateUser(user, ""); err != nil {
			t.Fatal(err)
		}
		return user
	}
	assertQuota := func(user *users.User, limit int64) {
		t.Helper()
		path := fmt.Sprintf("/personal/%d", user.ID)
		folder, err := state.GetFolderQuotaByPath(root, path)
		if limit == 0 {
			if err == nil {
				t.Fatalf("unexpected quota for %s: %+v", user.Username, folder)
			}
		} else if err != nil || folder.LimitBytes != limit || folder.Meter != quota.MeterAccounted {
			t.Fatalf("wrong personal quota for %s: %+v (%v)", user.Username, folder, err)
		}
	}

	call(http.MethodGet, "", member, http.StatusForbidden)
	call(http.MethodPut, `{"limitBytes":2000}`, manager, http.StatusForbidden)
	if initial := call(http.MethodGet, "", &admin, http.StatusOK); initial != 0 {
		t.Fatalf("unexpected initial default: %d", initial)
	}
	call(http.MethodPut, `{}`, &admin, http.StatusBadRequest)
	call(http.MethodPut, `{"limitBytes":-1}`, &admin, http.StatusBadRequest)
	call(http.MethodPut, `{"limitBytes":1000}`, &admin, http.StatusOK)
	first := createUser("personal-default-first")
	assertQuota(first, 1000)
	assertQuota(member, 0)

	firstQuota, err := state.GetFolderQuotaByPath(root, fmt.Sprintf("/personal/%d", first.ID))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := state.UpdateFolderQuota(firstQuota.ID, 1400, "", nil); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPut, `{"limitBytes":2000}`, &admin, http.StatusOK)
	second := createUser("personal-default-second")
	assertQuota(second, 2000)
	assertQuota(first, 1400)

	check := state.BuildReserveChecks(second, "Files", root, fmt.Sprintf("/personal/%d/file.txt", second.ID), "", 0, 2100)
	if err := state.ReserveQuota("default-limit", check); err == nil {
		t.Fatal("a new account could exceed its assigned personal quota")
	}

	t.Setenv("FILEBROWSER_WORKSPACE_SOURCE", "/invalid-workspace-source")
	failed := &users.User{FrontendUser: users.FrontendUser{Username: "personal-default-retry"}}
	if err := state.CreateUser(failed, ""); err == nil {
		t.Fatal("account creation succeeded without its configured quota")
	}
	if _, err := state.GetUserByUsername(failed.Username); err == nil {
		t.Fatal("account survived a failed quota assignment")
	}
	t.Setenv("FILEBROWSER_WORKSPACE_SOURCE", root)
	assertQuota(createUser(failed.Username), 2000)

	call(http.MethodPut, `{"limitBytes":0}`, &admin, http.StatusOK)
	assertQuota(createUser("personal-default-disabled"), 0)
	assertQuota(second, 2000)
}

func TestUsageShowsGitHubHandle(t *testing.T) {
	_, admin, _, _, _ := workspaceFixture(t)
	admin.Permissions.Admin = true
	user := users.User{FrontendUser: users.FrontendUser{Username: "legacy@example.test", LoginMethod: users.LoginMethodCloudflare}, GitHubUsername: "verified-handle", CloudflareIdentity: "fixture"}
	if err := state.CreateUser(&user, ""); err != nil {
		t.Fatal(err)
	}
	stored, err := state.GetUserByUsername(user.Username)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"?kind=personal", "?space=personal/" + strconv.FormatUint(stored.ID, 10)} {
		w := httptest.NewRecorder()
		status, err := workspaceUsageHandler(w, httptest.NewRequest("GET", "/workspaces/usage"+query, nil), &Context{User: admin})
		if err != nil || status != 200 || !strings.Contains(w.Body.String(), "verified-handle") || strings.Contains(w.Body.String(), "legacy@example.test") {
			t.Fatal(status, err, w.Body.String())
		}
	}
}

func TestUsageAdminPaginationAndMetadataBoundary(t *testing.T) {
	root, manager, _, _, _ := workspaceFixture(t)
	manager.Permissions.Admin = true
	dir := filepath.Join(root, "personal", strconv.FormatUint(manager.ID, 10))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("sample-%02d.txt", i)), []byte("abc"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	store, _ := state.Workspaces()
	service := store.StartUsage(root)
	service.Refresh()
	deadline := time.Now().Add(5 * time.Second)
	for (service.Status().Running || service.Status().Snapshot == nil) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	query := "/workspaces/usage?space=personal/" + strconv.FormatUint(manager.ID, 10) + "&sort=name&page=2"
	w := httptest.NewRecorder()
	status, err := workspaceUsageHandler(w, httptest.NewRequest("GET", query, nil), &Context{User: manager})
	if status != 200 || err != nil {
		t.Fatal(status, err)
	}
	var body struct {
		Rows  []usageRow `json:"rows"`
		Total int        `json:"total"`
		Page  int        `json:"page"`
	}
	if err = json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Total != 25 || body.Page != 2 || len(body.Rows) != 5 || body.Rows[0].Name != "sample-20.txt" {
		t.Fatalf("unexpected page: %+v", body)
	}
	if strings.Contains(w.Body.String(), "children") || strings.Contains(w.Body.String(), root) {
		t.Fatal("response leaked tree or host path")
	}
	for _, suffix := range []string{"&path=../", "&area=invalid", "&metric=invalid"} {
		status, _ = workspaceUsageHandler(httptest.NewRecorder(), httptest.NewRequest("GET", query+suffix, nil), &Context{User: manager})
		if status < 400 {
			t.Fatalf("invalid query accepted: %s", suffix)
		}
	}
}
