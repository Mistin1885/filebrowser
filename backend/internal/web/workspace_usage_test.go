package web

import (
	"encoding/json"
	"fmt"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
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
