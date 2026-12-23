package web

import (
	"path/filepath"
	"strings"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

// toolPathVisible applies the same lexical and resolved-path rules as file
// browsing. Index rows are source-relative and must stay inside the scan root.
func toolPathVisible(index *indexing.Index, scanRoot, userScope, username, hideExt, path string, isDir bool) bool {
	root := strings.TrimSuffix(scanRoot, "/")
	item := strings.TrimSuffix(path, "/")
	if item != root && !strings.HasPrefix(item, root+"/") {
		return false
	}
	if !isDir && utils.HideFileByExt(filepath.Base(path), hideExt) {
		return false
	}
	if !state.AccessPermitted(index.Path, utils.IndexPathFromNormalized(path, isDir), username) {
		return false
	}
	real, realIsDir, err := index.GetRealPathScoped(userScope, path)
	return err == nil && realIsDir == isDir && state.AccessPermittedAtRealPath(index, username, real, isDir)
}
