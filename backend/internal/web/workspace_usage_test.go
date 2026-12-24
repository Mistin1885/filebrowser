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

func TestWorkspaceCapacityUsesOnlyAuthorizedScopeAndApplicableQuota(t *testing.T) {
	root, manager, member, outsider, group := workspaceFixture(t)
	teamScope := "/teams/" + group.ID
	index := indexing.GetIndex("Files")
	index.Config.ResolvedRules.IndexingDisabled = false
	index.SetFolderSize(teamScope+"/", 4096)
	index.SetFolderSize(fmt.Sprintf("/personal/%d/", member.ID), 1024)
	if _, err := state.CreateFolderQuota(root, teamScope, member.ID, 8192, quota.MeterIndexSize); err != nil {
		t.Fatal(err)
	}
	read := func(user *users.User, workspace string, wantStatus int) workspaceCapacityResponse {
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
			if strings.Contains(w.Body.String(), root) || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatal("capacity response exposed a host path or was cacheable")
			}
		}
		return body
	}
	team := "team-" + group.ID
	read(outsider, team, http.StatusForbidden)
	read(nil, "personal", http.StatusForbidden)
	if data := read(member, team, http.StatusOK); data.UsedBytes == nil || *data.UsedBytes != 4096 || data.Quota == nil || data.Quota.FreeBytes != 4096 {
		t.Fatalf("wrong team capacity: %+v", data)
	}
	if data := read(member, "personal", http.StatusOK); data.UsedBytes == nil || *data.UsedBytes != 1024 || data.Quota != nil {
		t.Fatalf("wrong personal capacity: %+v", data)
	}
	if data := read(manager, team, http.StatusOK); data.Quota != nil {
		t.Fatalf("other member's quota leaked: %+v", data)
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
