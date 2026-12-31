package users

import "strings"

// CloudflareAccountAlias keeps the stored username unique without exposing email.
func CloudflareAccountAlias(identity string) string {
	return "github-" + identity[:min(len(identity), 24)]
}

func (u User) AccountName() string {
	if name := u.GitHubDisplayName(); name != "" && !strings.Contains(name, "@") {
		return name
	}
	if strings.Contains(u.Username, "@") {
		return strings.SplitN(u.Username, "@", 2)[0]
	}
	return u.Username
}

func (u User) GitHubDisplayName() string {
	if u.LoginMethod != LoginMethodCloudflare {
		return ""
	}
	if u.GitHubUsername != "" {
		return u.GitHubUsername
	}
	// Older records could store a verified login, email, or generated alias.
	if !strings.Contains(u.Username, "@") {
		return u.Username
	}
	return CloudflareAccountAlias(u.CloudflareIdentity)
}
