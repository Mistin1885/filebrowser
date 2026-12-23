package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

type CloudflareAccessConfig struct {
	Issuer      string
	Audience    string
	GitHubIDMap string
}

var cloudflareTeamDomain = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.cloudflareaccess\.com$`)

func CloudflareMode() bool {
	return Config.Auth.CloudflareAccess.Issuer != ""
}

func PasswordLoginAllowed(user *users.User) bool {
	return !CloudflareMode() || (user.LoginMethod == users.LoginMethodPassword &&
		user.Permissions.Admin && user.Username == PasswordAdminUsername())
}

func loadAuthMode() error {
	switch strings.TrimSpace(os.Getenv("FILEBROWSER_AUTH_MODE")) {
	case "", "local":
		return nil
	case "cloudflare":
	default:
		return fmt.Errorf("FILEBROWSER_AUTH_MODE must be local or cloudflare")
	}

	domain := strings.ToLower(strings.TrimSpace(os.Getenv("CF_TEAM_DOMAIN")))
	audience := strings.TrimSpace(os.Getenv("CF_ACCESS_AUD"))
	if !cloudflareTeamDomain.MatchString(domain) || audience == "" {
		return fmt.Errorf("cloudflare mode requires CF_TEAM_DOMAIN (your team hostname) and CF_ACCESS_AUD (the FileBrowser application audience)")
	}
	githubIDMap := strings.TrimSpace(os.Getenv("CF_GITHUB_ID_MAP"))
	if githubIDMap != "" {
		var users map[string]int64
		if err := json.Unmarshal([]byte(githubIDMap), &users); err != nil || users == nil {
			return fmt.Errorf("CF_GITHUB_ID_MAP must be a JSON object mapping Access user UUIDs to numeric GitHub user IDs")
		}
		for subject, id := range users {
			if strings.TrimSpace(subject) == "" || id <= 0 {
				return fmt.Errorf("CF_GITHUB_ID_MAP contains an invalid Access user UUID or GitHub user ID")
			}
		}
	}
	Config.Auth.CloudflareAccess = CloudflareAccessConfig{Issuer: "https://" + domain, Audience: audience, GitHubIDMap: githubIDMap}
	methods := &Config.Auth.Methods
	methods.PasswordAuth.Enabled = true
	methods.PasswordAuth.Signup = false
	methods.NoAuth = false
	methods.ProxyAuth.Enabled = false
	methods.JwtAuth.Enabled = false
	methods.LdapAuth.Enabled = false
	methods.OidcAuth.Enabled = false
	return nil
}
