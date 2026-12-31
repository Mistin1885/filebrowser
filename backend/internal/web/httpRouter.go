package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

const (
	time60s = 60 * time.Second
	time30s = 30 * time.Second
	time10s = 10 * time.Second
	time5s  = 5 * time.Second
)

// configureHTTPRouter registers all API, public, and static routes.
func configureHTTPRouter(router, api, publicRoutes, internalShareAPI *http.ServeMux) {
	registerShadowRegressionSink()
	if state.WorkspacesEnabled() {
		if store, err := state.Workspaces(); err == nil {
			if source, _, err := state.WorkspaceSource(); err == nil {
				store.StartUsage(source)
			}
		}
	}
	api.HandleFunc("GET /workspaces/policies", withAdmin(workspacePoliciesHandler))
	api.HandleFunc("GET /workspaces/usage", withUser(workspaceUsageHandler))
	api.HandleFunc("POST /workspaces/usage", withUser(workspaceUsageHandler))
	api.HandleFunc("GET /workspaces/usage/personal-default", withAdmin(workspacePersonalDefaultQuotaHandler))
	api.HandleFunc("PUT /workspaces/usage/personal-default", withAdmin(workspacePersonalDefaultQuotaHandler))
	api.HandleFunc("GET /workspaces/capacity", withUser(workspaceCapacityHandler))
	api.HandleFunc("GET /workspaces/shared", withUser(workspaceSharedHandler))
	api.HandleFunc("GET /workspaces/trash", withUser(workspaceTrashHandler))
	api.HandleFunc("POST /workspaces/trash", withUser(workspaceTrashHandler))
	api.HandleFunc("GET /workspaces", withUser(workspaceListHandler))
	api.HandleFunc("GET /workspaces/manage", withUser(workspaceManagementHandler))
	api.HandleFunc("PUT /workspaces/manage", withUser(workspaceManagementHandler))

	// health routes
	api.HandleFunc("GET /health", healthHandler)
	internalShareAPI.HandleFunc("GET /health", healthHandler)

	// ========================================
	// User Routes - /api/users/ (with public routes)
	// ========================================
	api.HandleFunc("GET /users", withUser(userGetHandler))
	api.HandleFunc("POST /users", withSelfOrAdmin(usersPostHandler))
	api.HandleFunc("PATCH /users", withUser(userPatchHandler))
	api.HandleFunc("PATCH /users/pinned-items", withUser(userPatchPinnedItemsHandler))
	api.HandleFunc("DELETE /users", withSelfOrAdmin(userDeleteHandler))
	internalShareAPI.HandleFunc("GET /users", withUser(userGetHandler))

	// ========================================
	// Auth Routes - /api/auth/
	// ========================================
	api.HandleFunc("POST /auth/login", withRateLimit(AuthRateLimitCredentialLockout, loginHelper(loginHandler)))
	api.HandleFunc("POST /auth/cloudflare/login", withRateLimit(AuthRateLimitModerate, cloudflareLoginHandler))
	api.HandleFunc("POST /auth/password/change-required", withoutUser(withRateLimitChain(AuthRateLimitCredentialLockout, changeRequiredPasswordHandler)))
	api.HandleFunc("POST /auth/logout", withOrWithoutUser(withRateLimitChain(AuthRateLimitModerate, logoutHandler)))
	api.HandleFunc("POST /auth/signup", withoutUser(withRateLimitChain(AuthRateLimitModerate, signupHandler)))
	api.HandleFunc("POST /auth/otp/generate", withOrWithoutUser(withRateLimitChain(AuthRateLimitModerate, generateOTPHandler)))
	api.HandleFunc("POST /auth/otp/verify", withOrWithoutUser(withRateLimitChain(AuthRateLimitCredentialLockout, verifyOTPHandler)))
	api.HandleFunc("POST /auth/renew", withUser(withRateLimitChain(AuthRateLimitAuthenticated, renewHandler)))
	api.HandleFunc("POST /auth/token", withUser(withRateLimitChain(AuthRateLimitAuthenticated, createApiTokenHandler)))
	api.HandleFunc("DELETE /auth/token", withUser(withRateLimitChain(AuthRateLimitAuthenticated, deleteApiTokenHandler)))
	api.HandleFunc("GET /auth/token/list", withUser(withRateLimitChain(AuthRateLimitAuthenticated, listApiTokensHandler)))
	api.HandleFunc("GET /auth/token", withUser(withRateLimitChain(AuthRateLimitAuthenticated, getApiTokenHandler)))
	api.HandleFunc("GET /auth/oidc/callback", withRateLimit(AuthRateLimitOIDC, oidcCallbackHandler))
	api.HandleFunc("GET /auth/oidc/login", withRateLimit(AuthRateLimitOIDC, oidcLoginHandler))
	api.HandleFunc("POST /auth/webauthn/begin-login", withoutUser(withRateLimitChain(AuthRateLimitCredential, beginPasskeyLoginHandler)))
	api.HandleFunc("POST /auth/webauthn/finish-login", withoutUser(withRateLimitChain(AuthRateLimitCredential, finishPasskeyLoginHandler)))
	api.HandleFunc("POST /auth/webauthn/begin-register", withUser(withRateLimitChain(AuthRateLimitAuthenticated, beginPasskeyRegistrationHandler)))
	api.HandleFunc("POST /auth/webauthn/finish-register", withUser(withRateLimitChain(AuthRateLimitAuthenticated, finishPasskeyRegistrationHandler)))
	api.HandleFunc("DELETE /auth/webauthn/{id}", withUser(withRateLimitChain(AuthRateLimitAuthenticated, deletePasskeyCredentialHandler)))

	// ========================================
	// Resources Routes - /api/resources/ (with public routes)
	// ========================================
	api.HandleFunc("GET /resources", withUser(resourceGetHandler))
	api.HandleFunc("GET /resources/items", withUser(itemsGetHandler))
	api.HandleFunc("DELETE /resources", withUser(resourceDeleteHandler))
	api.HandleFunc("POST /resources", withUser(ResourcePostHandler))
	api.HandleFunc("PUT /resources", withUser(resourcePutHandler))
	api.HandleFunc("PATCH /resources", withUser(ResourcePatchHandler))
	api.HandleFunc("DELETE /resources/bulk", withUser(ResourceBulkDeleteHandler))
	api.HandleFunc("POST /resources/archive", withUser(archiveCreateHandler))
	api.HandleFunc("POST /resources/unarchive", withUser(unarchiveHandler))
	api.HandleFunc("GET /resources/download", withUser(downloadHandler))
	api.HandleFunc("POST /resources/view-token", withOrWithoutUser(viewTokenHandler))
	api.HandleFunc("GET /resources/view", withTimeout(time60s, withUserHelper(viewHandler)))
	api.HandleFunc("GET /resources/preview", withTimeout(time30s, withUserHelper(previewHandler)))
	api.HandleFunc("GET /resources/preview/text", withTimeout(time30s, withUserHelper(textPreviewHandler)))
	api.HandleFunc("POST /resources/pause", withUser(resourcePauseHandler))
	internalShareAPI.HandleFunc("GET /resources", withHashFile(publicGetResourceHandler))
	internalShareAPI.HandleFunc("GET /resources/items", withHashFile(publicItemsGetHandler))
	internalShareAPI.HandleFunc("POST /resources", withHashFile(publicUploadHandler))
	internalShareAPI.HandleFunc("PUT /resources", withHashFile(publicPutHandler))
	internalShareAPI.HandleFunc("DELETE /resources", withHashFile(publicDeleteHandler))
	internalShareAPI.HandleFunc("DELETE /resources/bulk", withHashFile(publicBulkDeleteHandler))
	internalShareAPI.HandleFunc("PATCH /resources", withHashFile(publicPatchHandler))
	internalShareAPI.HandleFunc("GET /resources/download", withHashFile(publicDownloadHandler))
	internalShareAPI.HandleFunc("POST /resources/view-token", withHashFile(viewTokenHandler))
	internalShareAPI.HandleFunc("GET /resources/view", withTimeout(time60s, withHashFileHelper(PublicViewHandler)))
	internalShareAPI.HandleFunc("GET /resources/preview", withTimeout(time30s, withHashFileHelper(publicPreviewHandler)))
	internalShareAPI.HandleFunc("GET /resources/preview/text", withTimeout(time30s, withHashFileHelper(publicTextPreviewHandler)))
	internalShareAPI.HandleFunc("POST /resources/pause", withHashFile(PublicPauseHandler))
	// Legacy routes (backwards compatibility)
	api.HandleFunc("GET /raw", withUser(downloadHandler))
	internalShareAPI.HandleFunc("GET /raw", withHashFile(publicDownloadHandler))

	// ========================================
	// Access Routes - /api/access/
	// ========================================
	api.HandleFunc("GET /access", withAdmin(accessGetHandler))
	api.HandleFunc("POST /access", withAdmin(accessPostHandler))
	api.HandleFunc("PATCH /access", withAdmin(accessPatchHandler))
	api.HandleFunc("DELETE /access", withAdmin(accessDeleteHandler))
	api.HandleFunc("GET /access/groups", withAdmin(groupGetHandler))
	api.HandleFunc("POST /access/group", withAdmin(groupPostHandler))
	api.HandleFunc("PUT /access/group", withAdmin(groupPutHandler))
	api.HandleFunc("DELETE /access/group", withAdmin(groupDeleteHandler))
	api.HandleFunc("PUT /access/user-groups", withAdmin(userGroupsPutHandler))

	// ========================================
	// Share Routes - /api/share/
	// ========================================
	api.HandleFunc("GET /share/list", withPermShare(shareListHandler))
	api.HandleFunc("GET /share/direct", withPermShare(shareDirectDownloadHandler))
	api.HandleFunc("GET /share", withUser(shareGetHandler))
	api.HandleFunc("POST /share", withPermShare(sharePostHandler))
	api.HandleFunc("PATCH /share", withPermShare(sharePatchHandler))
	api.HandleFunc("DELETE /share", withPermShare(shareDeleteHandler))
	internalShareAPI.HandleFunc("GET /share/info", withOrWithoutUser(shareInfoHandler))
	internalShareAPI.HandleFunc("PATCH /share/pinned-items", withPermShare(sharePatchPinnedItemsHandler))
	internalShareAPI.HandleFunc("GET /share/image", withHashFile(getShareImage))

	// ========================================
	// Settings Routes - /api/settings/
	// ========================================
	api.HandleFunc("GET /settings", withAdmin(settingsGetHandler))
	api.HandleFunc("GET /settings/config", withAdmin(settingsConfigHandler))
	api.HandleFunc("GET /settings/analytics", withTimeout(time5s, withAdminHelper(settingsAnalyticsGetHandler)))
	api.HandleFunc("PUT /settings/analytics", withTimeout(time5s, withAdminHelper(settingsAnalyticsUpdateHandler)))
	api.HandleFunc("PATCH /settings/analytics", withTimeout(time5s, withAdminHelper(settingsAnalyticsUpdateHandler)))
	api.HandleFunc("GET /settings/analytics/preview", withTimeout(time30s, withAdminHelper(settingsAnalyticsPreviewHandler)))
	api.HandleFunc("GET /settings/shadow-regressions", withTimeout(time5s, withAdminHelper(settingsShadowRegressionsGetHandler)))
	api.HandleFunc("GET /settings/shadow-regressions/stats", withTimeout(time5s, withAdminHelper(settingsShadowRegressionStatsHandler)))
	api.HandleFunc("GET /settings/shadow-incompatible", withTimeout(time5s, withAdminHelper(settingsShadowIncompatibleGetHandler)))
	api.HandleFunc("DELETE /settings/shadow-regressions", withTimeout(time5s, withAdminHelper(settingsShadowRegressionsClearHandler)))
	api.HandleFunc("GET /settings/source", withTimeout(time5s, withUserHelper(settingsSourceGetHandler)))
	api.HandleFunc("PATCH /settings/source", withTimeout(time5s, withAdminHelper(settingsSourcePatchHandler)))
	api.HandleFunc("GET /settings/sources", withUser(getSourceInfoHandler))
	api.HandleFunc("GET /settings/user-defaults", withTimeout(time5s, withUserHelper(settingsUserDefaultsGetHandler)))
	api.HandleFunc("PATCH /settings/user-defaults", withTimeout(time5s, withAdminHelper(settingsUserDefaultsPatchHandler)))
	api.HandleFunc("GET /settings/sidebar-link-defaults", withTimeout(time5s, withUserHelper(settingsSidebarLinkDefaultsGetHandler)))
	api.HandleFunc("PATCH /settings/sidebar-link-defaults", withTimeout(time5s, withAdminHelper(settingsSidebarLinkDefaultsPatchHandler)))
	api.HandleFunc("GET /settings/share-defaults", withTimeout(time5s, withUserHelper(settingsShareDefaultsGetHandler)))
	api.HandleFunc("PATCH /settings/share-defaults", withTimeout(time5s, withAdminHelper(settingsShareDefaultsPatchHandler)))
	api.HandleFunc("GET /settings/media", withTimeout(time5s, withUserHelper(settingsMediaGetHandler)))
	api.HandleFunc("PATCH /settings/media", withTimeout(time5s, withAdminHelper(settingsMediaPatchHandler)))
	internalShareAPI.HandleFunc("GET /settings/sidebar-link-defaults", withTimeout(time5s, withUserHelper(settingsSidebarLinkDefaultsGetHandler)))
	api.HandleFunc("GET /settings/tool-access-defaults", withTimeout(time5s, withUserHelper(settingsToolAccessDefaultsGetHandler)))
	api.HandleFunc("PATCH /settings/tool-access-defaults", withTimeout(time5s, withAdminHelper(settingsToolAccessDefaultsPatchHandler)))
	internalShareAPI.HandleFunc("GET /settings/tool-access-defaults", withTimeout(time5s, withUserHelper(settingsToolAccessDefaultsGetHandler)))
	internalShareAPI.HandleFunc("GET /settings/user-defaults", withTimeout(time5s, withUserHelper(settingsUserDefaultsGetHandler)))
	internalShareAPI.HandleFunc("GET /settings/share-defaults", withTimeout(time5s, withUserHelper(settingsShareDefaultsGetHandler)))

	// ========================================
	// Quota Routes - /api/quotas/
	// ========================================
	api.HandleFunc("GET /quotas", withAdmin(quotasGetHandler))
	api.HandleFunc("POST /quotas", withAdmin(quotasPostHandler))
	api.HandleFunc("PATCH /quotas", withAdmin(quotasPatchHandler))
	api.HandleFunc("DELETE /quotas", withAdmin(quotasDeleteHandler))

	// ========================================
	// Tools Routes - /api/tools/
	// ========================================
	api.HandleFunc("GET /tools/search", withUser(withSearchToolAccess(searchHandler)))
	api.HandleFunc("GET /tools/duplicate-finder", withUser(withToolAccess(users.ToolDuplicateFinder)(duplicatesHandler)))
	api.HandleFunc("GET /tools/file-watcher", withAdmin(fileWatchHandler))
	api.HandleFunc("GET /tools/file-watcher/sse", withAdmin(fileWatchSSEHandler))
	api.HandleFunc("GET /tools/activity", withAdmin(ListHandler))
	api.HandleFunc("GET /tools/activity/grouped", withAdmin(GroupedHandler))
	api.HandleFunc("GET /tools/activity/export", withAdmin(ExportHandler))

	// ========================================
	// Media Routes - /api/media/ (with public routes)
	// ========================================
	api.HandleFunc("GET /media/subtitles", withTimeout(time60s, withUserHelper(subtitlesHandler)))
	api.HandleFunc("GET /media/metadata", withTimeout(time60s, withUserHelper(metadataHandler)))
	api.HandleFunc("GET /media/lyrics", withTimeout(time60s, withUserHelper(lyricsHandler)))
	api.HandleFunc("GET /media/stream", withTimeout(time60s, withUserHelper(streamHandler)))
	api.HandleFunc("POST /media/transcode/sessions", withUser(transcodeStartHandler))
	api.HandleFunc("GET /media/transcode/sessions", withUser(transcodeSessionsHandler))
	api.HandleFunc("GET /media/transcode/sessions/events", withUser(transcodeEventsHandler))
	api.HandleFunc("DELETE /media/transcode/sessions/{id}", withUser(transcodeSessionDeleteHandler))
	api.HandleFunc("PATCH /media/transcode/sessions/{id}/heartbeat", withUser(transcodeSessionHeartbeatHandler))
	api.HandleFunc("GET /media/transcode/sessions/{id}/index.m3u8", withUser(transcodePlaylistHandler))
	api.HandleFunc("GET /media/transcode/sessions/{id}/init.m4s", withUser(transcodeInitHandler))
	api.HandleFunc("GET /media/transcode/sessions/{id}/seg/{name}", withUser(transcodeSegmentHandler))
	internalShareAPI.HandleFunc("GET /media/subtitles", withTimeout(time60s, withHashFileHelper(publicSubtitlesHandler)))
	internalShareAPI.HandleFunc("GET /media/metadata", withTimeout(time60s, withHashFileHelper(publicMetadataHandler)))
	internalShareAPI.HandleFunc("GET /media/lyrics", withTimeout(time60s, withHashFileHelper(publicLyricsHandler)))
	internalShareAPI.HandleFunc("GET /media/stream", withTimeout(time60s, withHashFileHelper(publicStreamHandler)))

	// ========================================
	// OnlyOffice Routes - /api/office/ (with public routes)
	// ========================================
	api.HandleFunc("GET /office/config", withUser(onlyofficeClientConfigGetHandler))
	api.HandleFunc("POST /office/callback", withUser(onlyofficeCallbackHandler))
	api.HandleFunc("GET /office/callback", withUser(onlyofficeCallbackHandler))
	internalShareAPI.HandleFunc("POST /office/callback", withHashFile(onlyofficeCallbackHandler))
	internalShareAPI.HandleFunc("GET /office/callback", withHashFile(onlyofficeCallbackHandler))
	internalShareAPI.HandleFunc("GET /office/config", withHashFile(onlyofficeClientConfigGetHandler))

	// ========================================
	// WOPI Routes - /api/wopi/ (session for the SPA)
	// ========================================
	api.HandleFunc("GET /wopi/session", withUser(wopiSessionHandler))

	// ========================================
	// Misc Routes
	// ========================================
	api.HandleFunc("GET /events", withUser(SSEHandler))
	if settings.Env.IsDevMode {
		api.HandleFunc("GET /inspect-index", inspectIndex)
	}
	if settings.Env.IsDevMode || settings.Env.IsPlaywright {
		api.HandleFunc("GET /mock-data", mockData)
	}

	// Keep the entire legacy share API behind Access, even without Team Spaces.
	internalPath := settings.Config.Http.BaseURL + "internal"
	router.Handle(internalPath+"/api/", http.StripPrefix(internalPath+"/api", internalShareAPI))
	// Service Hub reserves /internal/. Bootstrap assets must also work without share routes.
	base := strings.TrimSuffix(settings.Config.Http.BaseURL, "/")
	router.Handle("GET "+base+"/static/", http.StripPrefix(base, http.HandlerFunc(staticAssetHandler)))
	if state.WorkspacesEnabled() {
		registerPublicFiles(publicRoutes)
	}

	// ========================================
	// Configure Main Router
	// ========================================
	apiPath := settings.Config.Http.BaseURL + "api"
	publicPath := settings.Config.Http.BaseURL + "public"
	webDavPath := settings.Config.Http.BaseURL + "dav"

	// Vite dev server proxy (same-origin HMR; must register before SPA catch-all)
	if settings.Env.IsDevMode {
		router.Handle("/__vite/", viteProxyHandler())
		router.Handle("GET /fonts/", http.HandlerFunc(rootFontHandler))
	}

	// Mount primary API and public routes
	router.Handle(apiPath+"/", http.StripPrefix(apiPath, api))
	router.Handle(publicPath+"/", http.StripPrefix(publicPath, publicRoutes))

	// WebDAV handler
	if !settings.Config.Http.DisableWebDAV {
		// Uses Basic Auth where password is JWT token
		// Note: do not trim /dav prefix here - webdav library requires it
		router.Handle(webDavPath+"/{source}/{path...}", withBasicAuth(webDAVHandler))
	}

	// WOPI host endpoints, called server to server by the editor. They carry
	// no session: the access_token in the query authenticates them.
	wopiFilePath := settings.Config.Http.BaseURL + "wopi/files/{id}"
	router.HandleFunc("GET "+wopiFilePath, withWopiToken(wopiCheckFileInfoHandler))
	router.HandleFunc("POST "+wopiFilePath, withWopiToken(wopiFilesPostHandler))
	router.HandleFunc("GET "+wopiFilePath+"/contents", withWopiToken(wopiGetFileHandler))
	router.HandleFunc("POST "+wopiFilePath+"/contents", withWopiToken(wopiPutFileHandler))

	router.HandleFunc("GET /favicon.svg", http.HandlerFunc(staticAssetHandler))

	// Index and utility routes
	router.HandleFunc(settings.Config.Http.BaseURL, withOrWithoutUser(indexHandler))
	router.HandleFunc(fmt.Sprintf("GET %vhealth", settings.Config.Http.BaseURL), healthHandler)
	router.Handle(fmt.Sprintf("%vswagger/", settings.Config.Http.BaseURL), withUser(swaggerHandler))

	// Base URL redirect (non-root deployments)
	if settings.Config.Http.BaseURL != "/" {
		router.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, settings.Config.Http.BaseURL, http.StatusMovedPermanently)
		})
	}
}
