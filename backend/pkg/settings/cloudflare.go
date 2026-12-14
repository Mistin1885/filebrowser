package settings

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

type CloudflareAccessConfig struct {
	Issuer   string
	Audience string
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
	Config.Auth.CloudflareAccess = CloudflareAccessConfig{Issuer: "https://" + domain, Audience: audience}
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
