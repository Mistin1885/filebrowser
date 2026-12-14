package settings

import "testing"

func TestLoadCloudflareAuthMode(t *testing.T) {
	previous := Config
	t.Cleanup(func() { Config = previous })
	Config.Auth = Auth{Methods: LoginMethods{
		NoAuth:       true,
		ProxyAuth:    ProxyAuthConfig{AuthCommon: AuthCommon{Enabled: true}},
		JwtAuth:      JwtAuthConfig{AuthCommon: AuthCommon{Enabled: true}},
		PasswordAuth: PasswordAuthConfig{Signup: true, AdminUsername: "operator"},
	}}
	t.Setenv("FILEBROWSER_AUTH_MODE", "local")
	t.Setenv("CF_TEAM_DOMAIN", "https://not-the-team.example")
	t.Setenv("CF_ACCESS_AUD", "")
	if err := loadAuthMode(); err != nil || CloudflareMode() || !Config.Auth.Methods.NoAuth {
		t.Fatalf("local mode changed existing settings: %v", err)
	}

	t.Setenv("FILEBROWSER_AUTH_MODE", "cloudflare")
	if err := loadAuthMode(); err == nil {
		t.Fatal("incomplete Cloudflare config accepted")
	}
	t.Setenv("CF_TEAM_DOMAIN", "team.cloudflareaccess.com")
	t.Setenv("CF_ACCESS_AUD", "filebrowser-audience")
	if err := loadAuthMode(); err != nil {
		t.Fatal(err)
	}
	methods := Config.Auth.Methods
	if !CloudflareMode() || !methods.PasswordAuth.Enabled || methods.PasswordAuth.Signup ||
		methods.NoAuth || methods.ProxyAuth.Enabled || methods.JwtAuth.Enabled ||
		PasswordAdminUsername() != "operator" {
		t.Fatalf("unexpected auth settings in Cloudflare mode: %+v", methods)
	}
}
