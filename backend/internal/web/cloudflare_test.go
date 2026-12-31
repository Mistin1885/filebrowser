package web

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	jwt "github.com/golang-jwt/jwt/v4"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

type accessTestTransport func(*http.Request) (*http.Response, error)

func (f accessTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCloudflareGitHubLoginAndAccountManagement(t *testing.T) {
	root, _, _, _, _ := workspaceFixture(t)
	setTestAuthKey(t)
	config := settings.CloudflareAccessConfig{
		Issuer: "https://team.cloudflareaccess.com", Audience: "filebrowser",
	}
	previous := settings.Config.Auth
	settings.Config.Auth.CloudflareAccess = config
	settings.Config.Auth.Methods = settings.LoginMethods{
		PasswordAuth: settings.PasswordAuthConfig{Enabled: true, AdminUsername: "admin", Signup: true},
	}
	settings.Config.Auth.TokenExpirationHours = 2
	t.Cleanup(func() { settings.Config.Auth = previous })

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(sub, audience, issuer, id string, expiry time.Time) string {
		t.Helper()
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": issuer, "aud": []string{audience}, "sub": sub, "jti": id,
			"email": "alice@example.test", "iat": time.Now().Add(-time.Minute).Unix(), "exp": expiry.Unix(),
		})
		token.Header["kid"] = "access-key"
		raw, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	expiry := time.Now().Add(time.Hour)
	github := sign("subject-a", config.Audience, config.Issuer, "github", expiry)
	otherProvider := sign("subject-a", config.Audience, config.Issuer, "other-idp", expiry)
	otherSubject := sign("subject-b", config.Audience, config.Issuer, "other-subject", expiry)
	jwks := map[string]any{"keys": []map[string]string{{
		"kty": "RSA", "kid": "access-key", "alg": "RS256", "use": "sig",
		"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
		"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
	}}}
	githubAvailable := true
	transport := accessTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "api.github.com" && r.URL.Scheme == "https" {
			if r.URL.Path != "/user/501" || r.Header.Get("Cookie") != "" {
				return nil, fmt.Errorf("GitHub lookup must send only the account ID")
			}
			if !githubAvailable {
				return &http.Response{StatusCode: http.StatusServiceUnavailable, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"id":501,"login":"bob_team"}`))}, nil
		}
		if r.URL.Scheme+"://"+r.URL.Host != config.Issuer {
			return nil, fmt.Errorf("unexpected identity host %s", r.URL.Host)
		}
		var payload any
		switch r.URL.Path {
		case "/cdn-cgi/access/certs":
			payload = jwks
		case "/cdn-cgi/access/get-identity":
			cookie, err := r.Cookie("CF_Authorization")
			if err != nil {
				return nil, err
			}
			sub, provider := "subject-a", "github"
			if cookie.Value == otherProvider {
				provider = "onetimepin"
			}
			if cookie.Value == otherSubject {
				sub = "subject-b"
			}
			if sub == "subject-b" {
				payload = map[string]any{"user_uuid": sub, "id": 501, "idp": map[string]string{"type": "github", "id": "idp-config"}}
			} else {
				payload = map[string]any{"user_uuid": sub, "login": "alice", "idp": map[string]string{"type": provider}}
			}
		default:
			return nil, fmt.Errorf("unexpected Access path %s", r.URL.Path)
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(raw))), Header: http.Header{"Content-Type": {"application/json"}}}, nil
	})
	prevClient := cloudflareClient
	cloudflareClient = newCloudflareAccess(config, &http.Client{Transport: transport})
	t.Cleanup(func() { cloudflareClient = prevClient })

	for _, account := range []struct {
		name  string
		admin bool
	}{{"admin", true}, {"alice", false}} {
		user := users.User{FrontendUser: users.FrontendUser{
			Username: account.name, LoginMethod: users.LoginMethodPassword,
			Permissions: users.Permissions{Admin: account.admin, Configured: true},
		}}
		if err := state.CreateUser(&user, "test-password"); err != nil {
			t.Fatal(err)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", wrapHandler(loginHelper(loginHandler)))
	mux.HandleFunc("POST /github", wrapHandler(cloudflareLoginHandler))
	mux.HandleFunc("POST /signup", wrapHandler(signupHandler))
	mux.HandleFunc("POST /users", withSelfOrAdmin(usersPostHandler))
	mux.HandleFunc("PATCH /users", withUser(userPatchHandler))
	mux.HandleFunc("GET /users", withUser(userGetHandler))
	mux.HandleFunc("PUT /workspaces/manage", withUser(workspaceManagementHandler))
	mux.HandleFunc("GET /workspaces/manage", withUser(workspaceManagementHandler))
	mux.HandleFunc("PUT /workspaces/usage/personal-default", withAdmin(workspacePersonalDefaultQuotaHandler))
	request := func(method, path, assertion string, cookie *http.Cookie, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-FileBrowser-Login", "github")
		r.Header.Set("X-Password", "test-password")
		r.Header.Set(cloudflareAssertionHeader, assertion)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, want, w.Body)
		}
		return w
	}
	admin := findSessionCookie(t, request("POST", "/login?username=admin", "", nil, "", 200))
	request("POST", "/login?username=alice", "", nil, "", 401)
	store, err := state.Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	oldIdentity := utils.HashSHA256(config.Issuer + "\x00subject-b")
	oldGitHub := users.User{
		CloudflareIdentity: oldIdentity,
		FrontendUser:       users.FrontendUser{Username: users.CloudflareAccountAlias(oldIdentity), LoginMethod: users.LoginMethodCloudflare},
	}
	if err := state.CreateUser(&oldGitHub, ""); err != nil {
		t.Fatal(err)
	}
	var common workspaces.Group
	commonBody := request("PUT", "/workspaces/manage", "", admin, `{"name":"Common","autoJoinGitHub":true,"members":[]}`, 200)
	if err := json.Unmarshal(commonBody.Body.Bytes(), &common); err != nil || !common.AutoJoinGitHub {
		t.Fatalf("default space was not saved: %s (%v)", commonBody.Body, err)
	}
	legacy, err := state.GetUserByUsername("alice")
	if err != nil {
		t.Fatal(err)
	}
	oldCookie := &http.Cookie{Name: sessionCookieName, Value: testSessionToken(t, &legacy, time.Hour)}
	request("GET", "/users?username=self", "", oldCookie, "", 401)
	request("POST", "/signup", "", nil, "", 405)
	request("POST", "/users", "", admin, "", 405)
	for _, raw := range []string{
		"", "forged", sign("subject-a", "wrong", config.Issuer, "aud", expiry),
		sign("subject-a", config.Audience, "https://other.cloudflareaccess.com", "iss", expiry),
		sign("subject-a", config.Audience, config.Issuer, "expired", time.Now().Add(-time.Second)),
	} {
		request("POST", "/github", raw, nil, "", 401)
	}
	request("POST", "/github", otherProvider, nil, "", 403)
	request("PUT", "/workspaces/usage/personal-default", "", admin, `{"limitBytes":1048576}`, 200)
	cloudSession := findSessionCookie(t, request("POST", "/github", github, nil, "", 200))
	if !cloudSession.Secure || !cloudSession.HttpOnly {
		t.Fatal("Cloudflare login did not issue a Secure, HttpOnly cookie")
	}
	userData := request("GET", "/users?username=self", github, cloudSession, "", 200)
	if strings.Contains(userData.Body.String(), "alice@example.test") ||
		strings.Contains(request("GET", "/users", github, cloudSession, "", 200).Body.String(), "alice@example.test") ||
		!strings.Contains(request("GET", "/users", "", admin, "", 200).Body.String(), `"email":"alice@example.test"`) {
		t.Fatal("verified email must only be returned in the admin list")
	}
	var account users.User
	if err := json.Unmarshal(userData.Body.Bytes(), &account); err != nil {
		t.Fatal(err)
	}
	if account.Username == "alice" || account.DisplayName != "alice" || account.Permissions.Admin || account.LoginMethod != users.LoginMethodCloudflare {
		t.Fatalf("unexpected provisioned account: %s, %s, admin=%t", account.Username, account.LoginMethod, account.Permissions.Admin)
	}
	stored, err := state.GetUserByUsername(account.Username)
	if err != nil {
		t.Fatal(err)
	}
	personalScope := fmt.Sprintf("/personal/%d", stored.ID)
	personalQuota, err := state.GetFolderQuotaByPath(root, personalScope)
	if err != nil || personalQuota.LimitBytes != 1048576 {
		t.Fatalf("first GitHub login did not provision the My Files quota: %+v, %v", personalQuota, err)
	}
	if _, err := state.GetFolderQuotaByPath(root, fmt.Sprintf("/personal/%d", oldGitHub.ID)); err == nil {
		t.Fatal("default quota was applied to an existing GitHub account")
	}
	if role, err := store.Role(common.ID, stored.ID); err != nil || role != workspaces.Editor {
		t.Fatalf("first GitHub login did not grant Editor: %q, %v", role, err)
	}
	scoped, err := scopedWorkspaceUser(&stored, "team-"+common.ID)
	if err != nil {
		t.Fatal(err)
	}
	if perms, _ := scoped.FilePermsForSourcePath(root); !perms.Create || !perms.Modify {
		t.Fatalf("automatically enrolled Editor cannot create or edit files: %+v", perms)
	}
	if _, err := store.Role(common.ID, legacy.ID); !errors.Is(err, workspaces.ErrForbidden) {
		t.Fatalf("the existing password account received the new GitHub membership: %v", err)
	}
	request("PATCH", "/users?username=self", github, cloudSession,
		`{"which":["permissions"],"data":{"permissions":{"admin":true}}}`, 403)
	request("PATCH", "/users?username="+account.Username, "", admin,
		`{"which":["displayName"],"data":{"displayName":"someone-else"}}`, 400)
	for _, raw := range []string{"", otherSubject, otherProvider} {
		request("GET", "/users?username=self", raw, cloudSession, "", 401)
	}
	request("PATCH", "/users?username="+account.Username, "", admin,
		`{"which":["loginMethod"],"data":{"loginMethod":"password"}}`, 403)
	request("PATCH", "/users?username="+account.Username, "", admin,
		`{"which":["permissions"],"data":{"permissions":{"admin":false,"share":true}}}`, 204)
	request("GET", "/workspaces/manage", github, cloudSession, "", 403)
	request("PATCH", "/users?username="+account.Username, "", admin,
		`{"which":["permissions"],"data":{"permissions":{"admin":true,"share":true}}}`, 204)
	request("GET", "/workspaces/manage", github, cloudSession, "", 200)
	request("PATCH", "/users?username=admin", github, cloudSession,
		`{"which":["permissions"],"data":{"permissions":{"admin":false}}}`, 403)
	request("PATCH", "/users?username="+account.Username, "", admin,
		`{"which":["permissions"],"data":{"permissions":{"admin":false,"share":true}}}`, 204)
	request("GET", "/workspaces/manage", github, cloudSession, "", 403)
	// The management page can change the automatically assigned role, and sign-in
	// must preserve that choice.
	request("PUT", "/workspaces/manage", "", admin,
		fmt.Sprintf(`{"id":%q,"name":"Common","revision":%d,"autoJoinGitHub":true,"members":[{"userId":"%d","role":"viewer"}]}`,
			common.ID, common.Revision+1, stored.ID), 200)
	request("POST", "/github", github, nil, "", 200)
	scoped, err = scopedWorkspaceUser(&stored, "team-"+common.ID)
	if err != nil {
		t.Fatal(err)
	}
	if perms, _ := scoped.FilePermsForSourcePath(root); !perms.View || perms.Create || perms.Modify || perms.Delete {
		t.Fatalf("manual role change did not persist through sign-in: %+v", perms)
	}

	// Removing a member must win over future sign-ins even while onboarding remains enabled.
	request("PUT", "/workspaces/manage", "", admin,
		fmt.Sprintf(`{"id":%q,"name":"Common","revision":%d,"autoJoinGitHub":true,"members":[]}`, common.ID, common.Revision+2), 200)
	request("PUT", "/workspaces/manage", "", admin,
		fmt.Sprintf(`{"name":"GitHub Team","members":[{"userId":"%d","role":"manager"}]}`, stored.ID), 200)
	newSession := findSessionCookie(t, request("POST", "/github", github, nil, "", 200))
	groupData := request("GET", "/workspaces/manage", github, newSession, "", 200)
	if !strings.Contains(groupData.Body.String(), "GitHub Team") {
		t.Fatal("new login did not retain the assigned team role")
	}
	newUserData := request("GET", "/users?username=self", github, newSession, "", 200)
	var updated users.User
	if err := json.Unmarshal(newUserData.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Username != account.Username || !updated.Permissions.Share || updated.LoginMethod != users.LoginMethodCloudflare {
		t.Fatal("subsequent login did not preserve account and edited permissions")
	}
	if _, err := store.Role(common.ID, stored.ID); !errors.Is(err, workspaces.ErrForbidden) {
		t.Fatal("subsequent sign-in re-added a removed member")
	}
	if current, err := state.GetFolderQuotaByPath(root, personalScope); err != nil || current.ID != personalQuota.ID {
		t.Fatal("subsequent GitHub sign-in replaced the per-user quota")
	}

	// An existing session can backfill the name from an Access identity with
	// only a numeric ID. A temporary lookup failure must leave the session usable.
	bobSession := &http.Cookie{Name: sessionCookieName, Value: testSessionToken(t, &oldGitHub, time.Hour)}
	readAccount := func(path, assertion string, cookie *http.Cookie) users.FrontendUser {
		t.Helper()
		var data users.FrontendUser
		if err := json.Unmarshal(request("GET", path, assertion, cookie, "", 200).Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	githubAvailable = false
	if bob := readAccount("/users?username=self", otherSubject, bobSession); bob.DisplayName != oldGitHub.Username {
		t.Fatalf("unexpected name before GitHub lookup succeeds: %q", bob.DisplayName)
	}
	githubAvailable = true
	bob := readAccount("/users?username=self", otherSubject, bobSession)
	if bob.Username != oldGitHub.Username || bob.DisplayName != "bob_team" {
		t.Fatalf("existing GitHub account did not retain its key and update its display name: %s / %s", bob.Username, bob.DisplayName)
	}
	var managedUsers []users.FrontendUser
	if err := json.Unmarshal(request("GET", "/users", "", admin, "", 200).Body.Bytes(), &managedUsers); err != nil {
		t.Fatal(err)
	}
	listed := false
	for _, user := range managedUsers {
		listed = listed || (user.Username == bob.Username && user.DisplayName == bob.DisplayName)
	}
	if !listed {
		t.Fatal("user management did not list the verified GitHub handle")
	}
	if managed := readAccount("/users?username="+bob.Username, "", admin); managed.DisplayName != bob.DisplayName {
		t.Fatalf("user management details showed a different display name: %q", managed.DisplayName)
	}
	if _, err := store.Role(common.ID, oldGitHub.ID); !errors.Is(err, workspaces.ErrForbidden) {
		t.Fatal("existing account received a retroactive enrollment")
	}
	settings.Config.Auth.CloudflareAccess = settings.CloudflareAccessConfig{}
	request("POST", "/github", github, nil, "", 404)
	request("GET", "/users?username=self", "", newSession, "", 401)
	request("POST", "/login?username=alice", "", nil, "", 200)
}
