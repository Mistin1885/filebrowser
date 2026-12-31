package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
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

func TestPublicFileIsolation(t *testing.T) {
	root, owner, member, _, group := workspaceFixture(t)
	id := "team-" + group.ID
	scoped, err := scopedWorkspaceUser(owner, id)
	if err != nil {
		t.Fatal(err)
	}
	path := "/teams/" + group.ID + "/report.txt"
	if err = os.WriteFile(filepath.Join(root, path), []byte("report"), 0600); err != nil {
		t.Fatal(err)
	}
	routes := http.NewServeMux()
	registerPublicFiles(routes)
	token := testSessionToken(t, member, time.Hour)
	for _, public := range []bool{false, true} {
		hash := fmt.Sprintf("test-file-%v", public)
		link := share.Share{UserID: owner.ID, SourcePath: root, ShareColumns: share.ShareColumns{Path: path, Hash: hash}}
		link.PublicLink = public
		link.AllowCreate, link.AllowModify, link.AllowDelete = true, true, true
		if err = bindWorkspaceShare(&link, scoped, id); err != nil {
			t.Fatal(err)
		}
		if public && (link.AllowCreate || link.AllowModify || link.AllowDelete || authorizeWorkspaceShare(member, &link) == nil) {
			t.Fatal("public file has member permissions")
		}
		if err = state.CreateShare(&link); err != nil {
			t.Fatal(err)
		}
		for _, action := range []string{"info", "view", "download"} {
			for _, auth := range []bool{false, true} {
				req := httptest.NewRequest("GET", "/api/resources/"+action+"?hash="+hash+"&file=/other.txt&inline=true", nil)
				if auth {
					req.Header.Set("Authorization", "Bearer "+token)
				}
				rec := httptest.NewRecorder()
				routes.ServeHTTP(rec, req)
				if !public && rec.Code != 404 {
					t.Fatal("internal file exposed", rec.Code)
				}
				if public && (rec.Code != 200 || (action != "info" && rec.Body.String() != "report")) {
					t.Fatal(action, rec.Code, rec.Body.String())
				}
				if public && action == "download" && !bytes.Contains([]byte(rec.Header().Get("Content-Disposition")), []byte("attachment")) {
					t.Fatal("unexpected inline download")
				}
			}
		}
	}
	for _, method := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		req := httptest.NewRequest(method, "/api/resources?hash=test-file-true", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		if rec.Code < 400 {
			t.Fatal(method, rec.Code)
		}
	}
}

func TestWorkspaceShareCreationAudience(t *testing.T) {
	root, owner, recipient, _, _ := workspaceFixture(t)
	user, err := scopedWorkspaceUser(owner, "personal")
	if err != nil {
		t.Fatal(err)
	}
	scope, _, _ := workspaceScope(owner, "personal")
	if err = os.WriteFile(filepath.Join(root, scope, "a.txt"), []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	user.AllowCustomShareURL = true
	for _, public := range []bool{false, true} {
		body := fmt.Sprintf(`{"source":"Files","path":"/a.txt","publicLink":%t,"customHash":"manual-alias-1234567","allowedUsernames":[%q]}`, public, recipient.Username)
		req := httptest.NewRequest("POST", "/share?workspace=personal", bytes.NewBufferString(body))
		if status, _ := sharePostHandler(httptest.NewRecorder(), req, &Context{User: user}); status != http.StatusForbidden {
			t.Fatalf("workspace accepted custom URL (public=%v): %d", public, status)
		}
	}
	for _, mode := range []string{"internal", "public"} {
		body := fmt.Sprintf(`{"source":"Files","path":"/a.txt","publicLink":%t,"allowedUsernames":[%q],"allowModify":true}`, mode == "public", recipient.Username)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/share?workspace=personal", bytes.NewBufferString(body))
		status, err := sharePostHandler(rec, req, &Context{User: user})
		if err != nil || status != 200 {
			t.Fatal(status, err)
		}
		var result share.ShareFrontend
		if err = json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains([]byte(result.ShareURL), []byte("/"+mode+"/share/")) || !bytes.Contains([]byte(result.DownloadURL), []byte("/"+mode+"/api/")) {
			t.Fatal(result.ShareURL, result.DownloadURL)
		}
		stored, err := state.GetShare(result.Hash)
		if err != nil || stored.PublicLink != (mode == "public") {
			t.Fatal("wrong audience", err)
		}
		if !strings.Contains(stored.TokenDownloadURL("example.com", "https", "test"), "/"+mode+"/api/resources/download?") {
			t.Fatal("incorrect token download route")
		}
		if stored.PublicLink && (stored.AllowModify || len(stored.RecipientIDs) != 0) {
			t.Fatal("unexpected public permissions")
		}
		if !stored.PublicLink && authorizeWorkspaceShare(recipient, &stored) != nil {
			t.Fatal("recipient lost access")
		}
	}
}

func TestPublicNamespace(t *testing.T) {
	_, owner, _, _, _ := workspaceFixture(t)
	settings.Config.Http.BaseURL = "/"
	previous := assetFs
	t.Cleanup(func() { assetFs = previous })
	assetFs = fstest.MapFS{
		"guest/viewer.js":  {Data: []byte("guest")},
		"guest/viewer.css": {Data: []byte("guest")},
		"assets/member.js": {Data: []byte("member")},
	}
	token := testSessionToken(t, owner, time.Hour)
	for _, enabled := range []string{"true", "false"} {
		t.Setenv("FILEBROWSER_TEAM_SPACES", enabled)
		mux := http.NewServeMux()
		configureHTTPRouter(mux, http.NewServeMux(), http.NewServeMux(), http.NewServeMux())
		get := func(path string) *httptest.ResponseRecorder {
			req := httptest.NewRequest("GET", path, nil)
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: token})
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			return rec
		}
		for _, path := range []string{"api/users", "api/settings/share-defaults", "api/office/config", "api/share/info", "api/resources", "static/assets/member.js", "static/site.webmanifest", "static/loginIcon", "static/config.generated.yaml", "share/abc/other", "files/", "settings"} {
			if rec := get("/public/" + path); rec.Code != 404 {
				t.Fatalf("unexpected public route %s: %d", path, rec.Code)
			}
		}
		if rec := get("/internal/static/assets/member.js"); rec.Body.String() != "member" {
			t.Fatalf("member asset unavailable %d", rec.Code)
		}
		for _, path := range []string{"share/demo", "share/demo/", "static/viewer.js", "static/viewer.css"} {
			rec := get("/public/" + path)
			if enabled == "false" {
				if rec.Code != 404 {
					t.Fatal("unexpected guest routing")
				}
				continue
			}
			if rec.Code != 200 || bytes.Contains(rec.Body.Bytes(), []byte("app-config")) || rec.Header().Get("Set-Cookie") != "" {
				t.Fatal(path, rec.Code, rec.Body.String())
			}
		}
	}
}
