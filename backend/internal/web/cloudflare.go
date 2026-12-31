package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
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
	username  string
	accountID int64
	expires   time.Time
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
	githubLogin        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`)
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

// Only the verified Access identity can establish the provider and GitHub account ID.
func (a *cloudflareAccess) verifiedGitHubProfile(ctx context.Context, assertion string, token *oidc.IDToken) (githubProfile, error) {
	key := utils.HashSHA256(assertion)
	now := time.Now()
	a.profilesMu.Lock()
	cached, ok := a.profiles[key]
	a.profilesMu.Unlock()
	if ok && now.Before(cached.expires) {
		return cached, nil
	}
	profile, err := a.fetchGitHubProfile(ctx, assertion, token)
	if err != nil {
		return githubProfile{}, err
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
	profile.expires = now.Add(15 * time.Minute)
	if token.Expiry.Before(profile.expires) {
		profile.expires = token.Expiry
	}
	a.profiles[key] = profile
	return profile, nil
}

func (a *cloudflareAccess) fetchGitHubProfile(ctx context.Context, assertion string, token *oidc.IDToken) (githubProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.config.Issuer+"/cdn-cgi/access/get-identity", nil)
	if err != nil {
		return githubProfile{}, err
	}
	req.AddCookie(&http.Cookie{Name: "CF_Authorization", Value: assertion})
	resp, err := a.client.Do(req)
	if err != nil {
		return githubProfile{}, errors.New("Cloudflare Access identity service is unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return githubProfile{}, errors.New("Cloudflare Access could not confirm the GitHub login")
	}
	var identity struct {
		Subject string          `json:"user_uuid"`
		Login   string          `json:"login"`
		ID      json.RawMessage `json:"id"`
		IDP     struct {
			Type string `json:"type"`
		} `json:"idp"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&identity); err != nil ||
		identity.Subject != token.Subject || identity.IDP.Type != "github" {
		return githubProfile{}, errors.New("sign in to Cloudflare Access with GitHub")
	}
	profile := githubProfile{}
	if githubLogin.MatchString(identity.Login) {
		profile.username = identity.Login
	}
	if id, err := strconv.ParseInt(strings.Trim(string(identity.ID), `"`), 10, 64); err == nil && id > 0 {
		profile.accountID = id
	}
	if profile.accountID <= 0 && profile.username == "" && a.config.GitHubIDMap != "" {
		var identities map[string]int64
		if json.Unmarshal([]byte(a.config.GitHubIDMap), &identities) == nil {
			profile.accountID = identities[token.Subject]
		}
	}
	return profile, nil
}

// GitHub's public API receives the numeric account ID without any Access token or user email.
func (a *cloudflareAccess) githubAccountName(ctx context.Context, profile githubProfile) string {
	if profile.accountID <= 0 {
		return profile.username
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/user/"+strconv.FormatInt(profile.accountID, 10), nil)
	if err != nil {
		return profile.username
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := a.client.Do(req)
	if err != nil {
		return profile.username
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return profile.username
	}
	var account struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&account) != nil ||
		account.ID != profile.accountID || !githubLogin.MatchString(account.Login) {
		return profile.username
	}
	return account.Login
}

func cloudflareIdentity(token *oidc.IDToken) string {
	return utils.HashSHA256(token.Issuer + "\x00" + token.Subject)
}

func saveGitHubUsername(user *users.User, name string) error {
	if name == "" || name == user.GitHubUsername {
		return nil
	}
	updated := *user
	updated.GitHubUsername = name
	if err := state.UpdateUser(&updated, "", "GitHubUsername"); err != nil {
		return err
	}
	user.GitHubUsername = name
	return nil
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
			if err := saveGitHubUsername(&account, preferredName); err != nil {
				return nil, err
			}
			return &account, nil
		}
		nameTaken = nameTaken || strings.EqualFold(account.Username, preferredName)
	}
	username := preferredName
	if nameTaken || users.ValidateUsername(username) != nil {
		username = users.CloudflareAccountAlias(identity)
		if strings.EqualFold(username, settings.PasswordAdminUsername()) {
			return nil, errors.New("Cloudflare username conflicts with the password administrator")
		}
	}
	user := users.User{
		CloudflareIdentity: identity,
		GitHubUsername:     preferredName,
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
	profile, err := access.verifiedGitHubProfile(r.Context(), assertion, token)
	if err != nil {
		return http.StatusForbidden, err
	}
	user, err := findOrCreateCloudflareUser(cloudflareIdentity(token), access.githubAccountName(r.Context(), profile))
	if err != nil {
		logger.Errorf("Cloudflare account provisioning failed: %v", err)
		return http.StatusInternalServerError, fmt.Errorf("could not provision Cloudflare account")
	}
	var claims struct {
		Email string `json:"email"`
	}
	if token.Claims(&claims) == nil && claims.Email != "" && claims.Email != user.GitHubEmail {
		updated := *user
		updated.GitHubEmail = claims.Email
		if err := state.UpdateUser(&updated, "", "GitHubEmail"); err != nil {
			return http.StatusInternalServerError, fmt.Errorf("could not save verified email")
		}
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
	_, err := configuredCloudflareAccess().profileForUser(r, user)
	return err == nil
}

func (a *cloudflareAccess) profileForUser(r *http.Request, user *users.User) (githubProfile, error) {
	assertion := r.Header.Get(cloudflareAssertionHeader)
	token, err := a.verify(r.Context(), assertion)
	if err != nil || user.CloudflareIdentity != cloudflareIdentity(token) {
		return githubProfile{}, fileErrors.ErrUnauthorized
	}
	return a.verifiedGitHubProfile(r.Context(), assertion, token)
}

// Backfill the display name when an existing Cloudflare session loads its profile.
func refreshMissingGitHubUsername(r *http.Request, user *users.User) {
	if !settings.CloudflareMode() || user.LoginMethod != users.LoginMethodCloudflare || user.GitHubUsername != "" {
		return
	}
	access := configuredCloudflareAccess()
	profile, err := access.profileForUser(r, user)
	if err != nil {
		return
	}
	if err := saveGitHubUsername(user, access.githubAccountName(r.Context(), profile)); err != nil {
		logger.Errorf("Unable to update GitHub display name: %v", err)
	}
}
