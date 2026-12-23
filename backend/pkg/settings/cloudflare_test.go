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
	t.Setenv("CF_GITHUB_ID_MAP", `{"subject":0}`)
	if err := loadAuthMode(); err == nil {
		t.Fatal("invalid GitHub ID mapping accepted")
	}
	t.Setenv("CF_GITHUB_ID_MAP", `{"subject":123}`)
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

func TestAdminPasswordEnvironmentOverride(t *testing.T) {
	original := Config.Auth
	t.Cleanup(func() { Config.Auth = original })
	Config.Auth.Methods.PasswordAuth.MinLength = 12
	Config.Auth.Methods.PasswordAuth.AdminPassword = "yaml-password"
	t.Setenv("FILEBROWSER_ADMIN_PASSWORD", "")
	if err := loadEnvConfig(); err != nil || PasswordAdminPassword() != "yaml-password" {
		t.Fatalf("an empty environment override replaced the configured password: %v", err)
	}
	t.Setenv("FILEBROWSER_ADMIN_PASSWORD", "short")
	if err := loadEnvConfig(); err == nil {
		t.Fatal("invalid environment password accepted")
	}
	t.Setenv("FILEBROWSER_ADMIN_PASSWORD", "env-test-password")
	if err := loadEnvConfig(); err != nil || PasswordAdminPassword() != "env-test-password" || !ConfigTriggersAdminPasswordReset() {
		t.Fatalf("valid password did not become the startup override: %v", err)
	}
}
