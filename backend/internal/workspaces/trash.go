package workspaces

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var trashMu sync.Mutex

type TrashEntry struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	DeletedAt int64  `json:"deletedAt"`
}

func trashRoot(source, scope string) (string, error) {
	source = filepath.Clean(source)
	parts := strings.Split(strings.Trim(scope, "/"), "/")
	if len(parts) != 2 || (parts[0] != "personal" && parts[0] != "teams") || parts[1] == "" || parts[1] == "." || parts[1] == ".." {
		return "", ErrForbidden
	}
	for _, r := range parts[1] {
		if r < '0' || r > '9' {
			return "", ErrForbidden
		}
	}
	root := os.Getenv("FILEBROWSER_TRASH_PATH")
	if root == "" {
		root = filepath.Join(filepath.Dir(source), "trash")
	}
	root = filepath.Clean(root)
	rel, err := filepath.Rel(source, root)
	if err != nil || rel == "." || !(rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		return "", fmt.Errorf("trash must be outside the indexed source")
	}
	// Do not adopt a symlink at any of the managed trash levels.
	for _, dir := range []string{root, filepath.Join(root, parts[0]), filepath.Join(root, parts[0], parts[1])} {
		if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
			return "", err
		}
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("invalid trash directory")
		}
	}
	return filepath.Join(root, parts[0], parts[1]), nil
}

// TrashFile journals metadata before moving bytes. An interrupted move leaves the
// original file intact; an interrupted cleanup leaves an ignored manifest. No
// automatic purge is performed. A same-filesystem rename is required.
func TrashFile(source, realPath string) error {
	trashMu.Lock()
	defer trashMu.Unlock()
	rel, err := filepath.Rel(source, realPath)
	if err != nil {
		return err
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) < 3 {
		return fmt.Errorf("cannot delete a workspace root")
	}
	scope := "/" + parts[0] + "/" + parts[1]
	root, err := trashRoot(source, scope)
	if err != nil {
		return err
	}
	raw := make([]byte, 16)
	if _, err = rand.Read(raw); err != nil {
		return err
	}
	entry := TrashEntry{ID: hex.EncodeToString(raw), Path: "/" + strings.Join(parts[2:], "/"), DeletedAt: time.Now().Unix()}
	body, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	manifest := filepath.Join(root, entry.ID+".json")
	f, err := os.OpenFile(manifest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(body); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(realPath, filepath.Join(root, entry.ID+".data")); err != nil {
		_ = os.Remove(manifest)
		return err
	}
	return nil
}
func TrashList(source, scope string) ([]TrashEntry, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	return trashList(source, scope)
}
func trashList(source, scope string) ([]TrashEntry, error) {
	root, err := trashRoot(source, scope)
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	entries := []TrashEntry{}
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, file.Name()))
		if err != nil {
			return nil, err
		}
		var entry TrashEntry
		if json.Unmarshal(raw, &entry) != nil || file.Name() != entry.ID+".json" {
			continue
		}
		if _, err = os.Lstat(filepath.Join(root, entry.ID+".data")); err == nil {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}
func Restore(source, scope, id string) (string, error) {
	trashMu.Lock()
	defer trashMu.Unlock()
	entries, err := trashList(source, scope)
	if err != nil {
		return "", err
	}
	var entry *TrashEntry
	for i := range entries {
		if entries[i].ID == id {
			entry = &entries[i]
			break
		}
	}
	if entry == nil {
		return "", ErrForbidden
	}
	root, err := trashRoot(source, scope)
	if err != nil {
		return "", err
	}
	scopeRoot := filepath.Join(source, scope)
	relative := strings.TrimPrefix(entry.Path, "/")
	if relative == "" || filepath.IsAbs(relative) || filepath.Clean(relative) != relative || relative == ".." || strings.HasPrefix(relative, "../") {
		return "", ErrForbidden
	}
	destination := filepath.Join(scopeRoot, relative)
	// Restore only into an existing, real parent within this workspace, never
	// following a replacement symlink or overwriting a newly created item.
	parent, err := filepath.EvalSymlinks(filepath.Dir(destination))
	if err != nil {
		return "", fmt.Errorf("restore the parent folder first")
	}
	actualRoot, err := filepath.EvalSymlinks(scopeRoot)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(actualRoot, parent)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", ErrForbidden
	}
	if _, err = os.Lstat(destination); !os.IsNotExist(err) {
		return "", ErrConflict
	}
	if err = os.Rename(filepath.Join(root, id+".data"), destination); err != nil {
		return "", err
	}
	if err = os.Remove(filepath.Join(root, id+".json")); err != nil {
		return entry.Path, err
	}
	return entry.Path, nil
}
