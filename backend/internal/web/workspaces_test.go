package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

func workspaceFixture(t *testing.T) (string, *users.User, *users.User, *users.User, workspaces.Group) {
	t.Helper()
	t.Setenv("FILEBROWSER_TEAM_SPACES", "true")
	setupTestEnv(t)
	root := t.TempDir()
	t.Setenv("FILEBROWSER_WORKSPACE_SOURCE", root)
	settings.Config.Server.SourceMap = map[string]*settings.Source{root: {Path: root, Name: "Files"}}
	settings.Config.Server.NameToSource = map[string]*settings.Source{"Files": settings.Config.Server.SourceMap[root]}
	settings.InitializeUserResolvers()
	indexing.SetTestIndex("Files", root)
	indexing.GetIndex("Files").Config.ResolvedRules.IndexingDisabled = true
	t.Cleanup(indexing.ClearTestIndices)
	mk := func(name string) *users.User {
		u := users.User{FrontendUser: users.FrontendUser{Username: name, Permissions: users.Permissions{Share: true}}, BackendScopes: []users.BackendScope{{Path: root, Scope: "/", Permissions: users.SourceFilePermissions{View: true, Download: true, Create: true, Modify: true, Delete: true, Configured: true}}}, Version: users.SourcePermissionsMigrationVersion}
		if err := state.CreateUser(&u, ""); err != nil {
			t.Fatal(err)
		}
		fresh, err := state.GetUserByUsername(name)
		if err != nil {
			t.Fatal(err)
		}
		return &fresh
	}
	manager := mk("workspace-manager")
	member := mk("workspace-member")
	outsider := mk("workspace-outsider")
	store, err := state.Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	group, err := store.Save(manager.ID, true, workspaces.Group{Name: "FDE", Members: []workspaces.Member{{UserID: manager.ID, Role: workspaces.Manager}, {UserID: member.ID, Role: workspaces.Viewer}}})
	if err != nil {
		t.Fatal(err)
	}
	return root, manager, member, outsider, group
}
func TestWorkspaceScopeAcrossAuthenticatedFileRoutes(t *testing.T) {
	root, manager, member, outsider, group := workspaceFixture(t)
	token := testSessionToken(t, member, time.Hour)
	for _, endpoint := range []string{"/resources", "/resources/items", "/resources/download", "/resources/preview", "/resources/view", "/media/stream", "/tools/search", "/events", "/office/callback", "/wopi/session", "/dav/Files/a"} {
		t.Run(endpoint, func(t *testing.T) {
			req := httptest.NewRequest("GET", endpoint+"?workspace=team-"+group.ID, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			called := false
			fn := withUserHelper(func(w http.ResponseWriter, r *http.Request, d *Context) (int, error) {
				called = true
				scope, err := d.User.GetScopeForSourcePath(root)
				if err != nil || scope != "/teams/"+group.ID {
					t.Fatalf("unscoped endpoint: %s %v", scope, err)
				}
				perms, _ := d.User.FilePermsForSourcePath(root)
				if perms.Create || perms.Delete || perms.Modify || !perms.View {
					t.Fatal("viewer permissions incorrect", perms)
				}
				return 200, nil
			})
			status, err := fn(httptest.NewRecorder(), req, &Context{})
			if status != 200 || err != nil || !called {
				t.Fatalf("authentication failed %d %v", status, err)
			}
		})
	}
	if scope, _ := member.GetScopeForSourcePath(root); scope != "/" {
		t.Fatal("cached user mutated")
	}
	if _, err := scopedWorkspaceUser(outsider, "team-"+group.ID); err == nil {
		t.Fatal("outsider allowed")
	}
	if _, err := scopedWorkspaceUser(manager, "team-../1"); err == nil {
		t.Fatal("malformed space allowed")
	}
	p, err := scopedWorkspaceUser(member, "personal")
	if err != nil {
		t.Fatal(err)
	}
	if scope, _ := p.GetScopeForSourcePath(root); scope != fmt.Sprintf("/personal/%d", member.ID) {
		t.Fatal("wrong personal root")
	}
}
func TestWorkspaceManagerAPIAndRevocation(t *testing.T) {
	_, manager, member, _, group := workspaceFixture(t)
	store, _ := state.Workspaces()
	memberToken := testSessionToken(t, member, time.Hour)
	req := httptest.NewRequest("GET", "/workspaces/manage", nil)
	req.Header.Set("Authorization", "Bearer "+memberToken)
	status, err := withUserHelper(workspaceManagementHandler)(httptest.NewRecorder(), req, &Context{})
	if status != http.StatusForbidden {
		t.Fatalf("user can manage: %d %v", status, err)
	}
	group.Members = group.Members[:1]
	if _, err = store.Save(manager.ID, true, group); err != nil {
		t.Fatal(err)
	}
	req = httptest.NewRequest("GET", "/resources?workspace=team-"+group.ID, nil)
	req.Header.Set("Authorization", "Bearer "+memberToken)
	status, err = withUserHelper(func(http.ResponseWriter, *http.Request, *Context) (int, error) {
		t.Fatal("revoked user reached file handler")
		return 200, nil
	})(httptest.NewRecorder(), req, &Context{})
	if status != http.StatusForbidden {
		t.Fatalf("old session retained access: %d %v", status, err)
	}
}
func TestWorkspaceShareCannotBypassGroupOrExpiredSession(t *testing.T) {
	root, manager, member, outsider, group := workspaceFixture(t)
	scoped, err := scopedWorkspaceUser(manager, "team-"+group.ID)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "teams", group.ID, "report.txt")
	if err = os.WriteFile(file, []byte("team"), 0600); err != nil {
		t.Fatal(err)
	}
	link := share.Share{UserID: manager.ID, SourcePath: root, ShareColumns: share.ShareColumns{Hash: "workspace-share", Path: "/teams/" + group.ID + "/report.txt"}}
	if err = bindWorkspaceShare(&link, scoped, "team-"+group.ID); err != nil {
		t.Fatal(err)
	}
	link.AllowModify = true
	if err = authorizeWorkspaceShare(member, &link); err != nil || link.AllowModify {
		t.Fatal("viewer got share write access", err)
	}
	if err = authorizeWorkspaceShare(outsider, &link); err == nil {
		t.Fatal("outsider followed team share")
	}
	request := httptest.NewRequest("GET", "/resources?hash=workspace-share", nil)
	request.Header.Set("Authorization", "Bearer "+testSessionToken(t, member, -time.Hour))
	if err = authenticateWorkspaceShare(httptest.NewRecorder(), request, &Context{}, &link); err == nil {
		t.Fatal("expired share session accepted")
	}
	store, _ := state.Workspaces()
	group.Members = group.Members[:1]
	if _, err = store.Save(manager.ID, true, group); err != nil {
		t.Fatal(err)
	}
	if err = authorizeWorkspaceShare(member, &link); err == nil {
		t.Fatal("removed member followed old share")
	}
}
func TestWorkspacePersonalShareAndSymlinkBoundary(t *testing.T) {
	root, owner, recipient, outsider, _ := workspaceFixture(t)
	scoped, err := scopedWorkspaceUser(owner, "personal")
	if err != nil {
		t.Fatal(err)
	}
	scope, _ := scoped.GetScopeForSourcePath(root)
	file := filepath.Join(root, scope, "draft.txt")
	if err = os.WriteFile(file, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	link := share.Share{UserID: owner.ID, SourcePath: root, ShareColumns: share.ShareColumns{Path: scope + "/draft.txt"}, ShareSettings: share.ShareSettings{ShareLimits: share.ShareLimits{AllowedUsernames: []string{recipient.Username}}}}
	if err = bindWorkspaceShare(&link, scoped, "personal"); err != nil {
		t.Fatal(err)
	}
	if err = authorizeWorkspaceShare(recipient, &link); err != nil {
		t.Fatal(err)
	}
	if link.SourceURL(recipient) != "" {
		t.Fatal("recipient was linked to their own unrelated personal file")
	}
	if err = authorizeWorkspaceShare(outsider, &link); err == nil {
		t.Fatal("private share leaked")
	}
	if err = os.Rename(file, file+".original"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(root, "teams"), file); err != nil {
		t.Fatal(err)
	}
	if err = authorizeWorkspaceShare(recipient, &link); err == nil {
		t.Fatal("escaping symlink accepted")
	}
	// Client cannot submit a cross-space role edit through the management endpoint.
	body, _ := json.Marshal(workspaces.Group{ID: "999", Name: "other", Revision: 1})
	req := httptest.NewRequest("PUT", "/workspaces/manage", bytes.NewReader(body))
	status, _ := workspaceManagementHandler(httptest.NewRecorder(), req, &Context{User: recipient})
	if status != 403 {
		t.Fatal("forged management target", status)
	}
}

func TestWorkspaceRoleReplacesLegacyScopeButHonorsReadOnly(t *testing.T) {
	root, manager, _, _, group := workspaceFixture(t)
	manager.BackendScopes[0].Permissions = users.SourceFilePermissions{View: true, Download: true, Configured: true}
	scoped, err := scopedWorkspaceUser(manager, "team-"+group.ID)
	if err != nil {
		t.Fatal(err)
	}
	caps, _ := scoped.FilePermsForSourcePath(root)
	if !caps.Create || !caps.Modify || !caps.Delete {
		t.Fatal("space manager inherited legacy read-only default", caps)
	}
	settings.Config.Server.SourceMap[root].Config.ReadOnly = true
	scoped, err = scopedWorkspaceUser(manager, "team-"+group.ID)
	if err != nil {
		t.Fatal(err)
	}
	caps, _ = scoped.FilePermsForSourcePath(root)
	if caps.Create || caps.Modify || caps.Delete {
		t.Fatal("source read-only policy bypassed", caps)
	}
}
