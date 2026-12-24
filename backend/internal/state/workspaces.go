package state

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/google/uuid"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/quota"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/sqldb"
	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/settings"
)

var workspaceStore *workspaces.Store

// Team spaces are explicitly enabled for this deployment. Existing installations
// keep their source/scope semantics until an operator opts in.
func WorkspacesEnabled() bool { return os.Getenv("FILEBROWSER_TEAM_SPACES") == "true" }
func Workspaces() (*workspaces.Store, error) {
	if !WorkspacesEnabled() || workspaceStore == nil {
		return nil, fmt.Errorf("team spaces are not enabled")
	}
	return workspaceStore, nil
}

// WorkspaceSource returns the configured filesystem path and display name.
func WorkspaceSource() (string, string, error) {
	path := os.Getenv("FILEBROWSER_WORKSPACE_SOURCE")
	source, ok := settings.Config.Server.SourceMap[path]
	if !ok || source == nil {
		return "", "", fmt.Errorf("FILEBROWSER_WORKSPACE_SOURCE must match a configured source path")
	}
	return source.Path, source.Name, nil
}

const personalDefaultQuotaSetting = "workspace_personal_default_quota_bytes"

func PersonalDefaultQuotaBytes() (int64, error) {
	return readPersonalDefaultQuota(sqlDb.GetSetting(personalDefaultQuotaSetting))
}

func SavePersonalDefaultQuotaBytes(limit int64) error {
	if limit < 0 {
		return fmt.Errorf("default quota must be non-negative")
	}
	return sqlDb.SaveSetting(personalDefaultQuotaSetting, limit)
}

func readPersonalDefaultQuota(data []byte, err error) (int64, error) {
	if errors.Is(err, sqldb.ErrSettingNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var limit int64
	if err := json.Unmarshal(data, &limit); err != nil {
		return 0, fmt.Errorf("read personal default quota: %w", err)
	}
	if limit < 0 {
		return 0, fmt.Errorf("invalid personal default quota")
	}
	return limit, nil
}

func persistNewUser(user *users.User) error {
	if !WorkspacesEnabled() {
		return sqlDb.CreateUser(user)
	}
	var newQuota *quota.FolderQuota
	err := sqlDb.CreateUserWithTx(user, func(tx *sql.Tx) error {
		if user.LoginMethod == users.LoginMethodCloudflare && user.CloudflareIdentity != "" {
			if err := workspaces.EnrollNewGitHubUser(tx, user.ID); err != nil {
				return err
			}
		}
		limit, err := readPersonalDefaultQuota(sqlDb.GetSettingTx(tx, personalDefaultQuotaSetting))
		if err != nil || limit == 0 {
			return err
		}
		source, _, err := WorkspaceSource()
		if err != nil {
			return err
		}
		// A new personal root starts empty. Count writes from the first upload,
		// even if the source has no index yet.
		newQuota = &quota.FolderQuota{
			ID:         uuid.NewString(),
			Source:     source,
			Path:       "/personal/" + strconv.FormatUint(user.ID, 10),
			LimitBytes: limit,
			Meter:      quota.MeterAccounted,
		}
		return sqlDb.SaveFolderQuotaTx(tx, newQuota)
	})
	if err != nil {
		return err
	}
	if newQuota != nil {
		quotasMux.Lock()
		storeFolderQuota(*newQuota)
		quotasMux.Unlock()
	}
	return nil
}
