package web

import (
	"github.com/gtsteffaniak/filebrowser/backend/internal/adapters/fs/files"
	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
	"strings"
)

func deleteWorkspaceResource(source, bound, indexPath string, isDir bool) error {
	if err := files.DeleteFiles(source, bound, indexPath, isDir); err != nil {
		return err
	}
	if !state.WorkspacesEnabled() {
		return nil
	}
	index := indexing.GetIndex(source)
	if index == nil {
		return nil
	}
	links, err := state.GetAllShares()
	if err != nil {
		return err
	}
	path := "/" + strings.Trim(indexPath, "/")
	for _, link := range links {
		if link.WorkspaceID != "" && link.SourcePath == index.Path && (strings.TrimRight(link.Path, "/") == path || (isDir && strings.HasPrefix(link.Path, path+"/"))) {
			if err = state.DeleteShare(link.Hash); err != nil {
				return err
			}
		}
	}
	return nil
}
