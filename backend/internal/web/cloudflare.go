package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gtsteffaniak/filebrowser/backend/internal/activity"
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	fileErrors "github.com/gtsteffaniak/filebrowser/backend/internal/errors"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
	"github.com/gtsteffaniak/go-logger/logger"
)

const cloudflareAssertionHeader = "Cf-Access-Jwt-Assertion"

type cloudflareAccess struct {
	config     settings.CloudflareAccessConfig
	client     *http.Client
	verifier   *oidc.IDTokenVerifier
	profilesMu sync.Mutex
	profiles   map[string]githubProfile
}

type githubProfile struct {
	username string
	expires  time.Time
}

func newCloudflareAccess(config settings.CloudflareAccessConfig, client *http.Client) *cloudflareAccess {
	ctx := oidc.ClientContext(context.Background(), client)
	keys := oidc.NewRemoteKeySet(ctx, config.Issuer+"/cdn-cgi/access/certs")
	return &cloudflareAccess{
		config:   config,
		client:   client,
		profiles: make(map[string]githubProfile),
		verifier: oidc.NewVerifier(config.Issuer, keys, &oidc.Config{
			ClientID:             config.Audience,
			SupportedSigningAlgs: []string{"RS256"},
		}),
	}
}

var (
	cloudflareClientMu sync.Mutex
	cloudflareClient   *cloudflareAccess
	cloudflareCreateMu sync.Mutex
	githubLogin        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	accessEmail        = regexp.MustCompile(`^[A-Za-z0-9._+%-]+@[A-Za-z0-9.-]+$`)
)

func configuredCloudflareAccess() *cloudflareAccess {
	cloudflareClientMu.Lock()
	defer cloudflareClientMu.Unlock()
	config := settings.Config.Auth.CloudflareAccess
	if cloudflareClient == nil || cloudflareClient.config != config {
		cloudflareClient = newCloudflareAccess(config, &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		})
	}
	return cloudflareClient
}

func (a *cloudflareAccess) verify(ctx context.Context, assertion string) (*oidc.IDToken, error) {
	if assertion == "" || len(assertion) > 16384 {
		return nil, errors.New("Cloudflare Access login required")
	}
	token, err := a.verifier.Verify(ctx, assertion)
	if err != nil {
		return nil, errors.New("invalid or expired Cloudflare Access identity")
	}
	var claims struct {
		Email     string `json:"email"`
		NotBefore int64  `json:"nbf"`
	}
	if err := token.Claims(&claims); err != nil || claims.Email == "" || token.Subject == "" ||
		token.IssuedAt.IsZero() || token.IssuedAt.Unix() <= 0 || token.IssuedAt.After(time.Now().Add(5*time.Second)) ||
		claims.NotBefore > time.Now().Unix() {
		return nil, errors.New("invalid Cloudflare Access user claims")
	}
	return token, nil
}

// Check the provider against Cloudflare's identity endpoint using the verified token.
// An asserted email or GitHub name by itself is never used to bind an account.
func (a *cloudflareAccess) githubUsername(ctx context.Context, assertion string, token *oidc.IDToken) (string, error) {
	key := utils.HashSHA256(assertion)
	now := time.Now()
	a.profilesMu.Lock()
	cached, ok := a.profiles[key]
	a.profilesMu.Unlock()
	if ok && now.Before(cached.expires) {
		return cached.username, nil
	}
	username, err := a.fetchGitHubUsername(ctx, assertion, token)
	if err != nil {
		return "", err
	}
	a.profilesMu.Lock()
	defer a.profilesMu.Unlock()
	if len(a.profiles) >= 256 {
		for key, profile := range a.profiles {
			if !now.Before(profile.expires) {
				delete(a.profiles, key)
			}
		}
		if len(a.profiles) >= 256 {
			for key := range a.profiles {
				delete(a.profiles, key)
				break
			}
		}
	}
	expires := now.Add(15 * time.Minute)
	if token.Expiry.Before(expires) {
		expires = token.Expiry
	}
	a.profiles[key] = githubProfile{username: username, expires: expires}
	return username, nil
}

func (a *cloudflareAccess) fetchGitHubUsername(ctx context.Context, assertion string, token *oidc.IDToken) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.config.Issuer+"/cdn-cgi/access/get-identity", nil)
	if err != nil {
		return "", err
	}
	req.AddCookie(&http.Cookie{Name: "CF_Authorization", Value: assertion})
	resp, err := a.client.Do(req)
	if err != nil {
		return "", errors.New("Cloudflare Access identity service is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("Cloudflare Access could not confirm the GitHub login")
	}
	var identity struct {
		Subject string `json:"user_uuid"`
		Login   string `json:"login"`
		IDP     struct {
			Type string `json:"type"`
		} `json:"idp"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&identity); err != nil ||
		identity.Subject != token.Subject || identity.IDP.Type != "github" {
		return "", errors.New("sign in to Cloudflare Access with GitHub")
	}
	if githubLogin.MatchString(identity.Login) {
		return identity.Login, nil
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := token.Claims(&claims); err != nil {
		return "", errors.New("invalid Cloudflare Access user claims")
	}
	if len(claims.Email) <= 128 && accessEmail.MatchString(claims.Email) {
		return claims.Email, nil
	}
	return "", nil
}

func cloudflareIdentity(token *oidc.IDToken) string {
	return utils.HashSHA256(token.Issuer + "\x00" + token.Subject)
}

func findOrCreateCloudflareUser(identity, preferredName string) (*users.User, error) {
	// Serialize first logins so simultaneous requests cannot create two users
	// for the same Cloudflare identity.
	cloudflareCreateMu.Lock()
	defer cloudflareCreateMu.Unlock()
	accounts, err := state.GetAllUsers()
	if err != nil {
		return nil, err
	}
	nameTaken := strings.EqualFold(preferredName, settings.PasswordAdminUsername())
	for _, account := range accounts {
		if account.LoginMethod == users.LoginMethodCloudflare && account.CloudflareIdentity == identity {
			return &account, nil
		}
		nameTaken = nameTaken || strings.EqualFold(account.Username, preferredName)
	}
	username := preferredName
	if nameTaken || users.ValidateUsername(username) != nil {
		username = "github-" + identity[:24]
		if strings.EqualFold(username, settings.PasswordAdminUsername()) {
			return nil, errors.New("Cloudflare username conflicts with the password administrator")
		}
	}
	user := users.User{
		CloudflareIdentity: identity,
		FrontendUser: users.FrontendUser{
			LoginMethod: users.LoginMethodCloudflare,
			Username:    username,
			Permissions: settings.ConvertPermissionsToUsers(state.EffectiveUserDefaults().Account.Permissions),
		},
	}
	user.Permissions.Admin = false
	user.Permissions.Configured = true
	if err := state.CreateUser(&user, ""); err != nil {
		return nil, err
	}
	if err := files.MakeUserDirs(&user, true); err != nil {
		logger.Error(err.Error())
	}
	return &user, nil
}

func cloudflareLoginHandler(w http.ResponseWriter, r *http.Request, _ *Context) (int, error) {
	if !settings.CloudflareMode() {
		return http.StatusNotFound, nil
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-FileBrowser-Login") != "github" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		return http.StatusForbidden, fileErrors.ErrUnauthorized
	}
	assertion := r.Header.Get(cloudflareAssertionHeader)
	access := configuredCloudflareAccess()
	token, err := access.verify(r.Context(), assertion)
	if err != nil {
		return http.StatusUnauthorized, err
	}
	username, err := access.githubUsername(r.Context(), assertion, token)
	if err != nil {
		return http.StatusForbidden, err
	}
	user, err := findOrCreateCloudflareUser(cloudflareIdentity(token), username)
	if err != nil {
		logger.Errorf("Cloudflare account provisioning failed: %v", err)
		return http.StatusInternalServerError, fmt.Errorf("could not provision Cloudflare account")
	}
	status, err := printToken(w, r, user, "")
	if err == nil && status == 0 {
		activity.RecordLogin(r, user)
	}
	return status, err
}

func authModeAllowsRequest(r *http.Request, user *users.User) bool {
	if !settings.CloudflareMode() {
		return user.LoginMethod != users.LoginMethodCloudflare
	}
	if user.LoginMethod != users.LoginMethodCloudflare {
		// Named API keys may omit the admin permission after applying their caps.
		return user.LoginMethod == users.LoginMethodPassword && user.Username == settings.PasswordAdminUsername()
	}
	access := configuredCloudflareAccess()
	assertion := r.Header.Get(cloudflareAssertionHeader)
	token, err := access.verify(r.Context(), assertion)
	if err != nil || user.CloudflareIdentity != cloudflareIdentity(token) {
		return false
	}
	_, err = access.githubUsername(r.Context(), assertion, token)
	return err == nil
}
