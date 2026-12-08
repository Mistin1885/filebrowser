package state

import (
	"fmt"
	"github.com/gtsteffaniak/filebrowser/backend/internal/workspaces"
	"os"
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
