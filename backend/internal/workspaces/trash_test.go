package workspaces

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestTrashRestoreIsolationAndConflict(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "files")
	scope := "/personal/3"
	dir := filepath.Join(source, scope)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(dir, "test.txt")
	if err := os.WriteFile(original, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := TrashFile(source, original); err != nil {
		t.Fatal(err)
	}
	entries, err := TrashList(source, scope)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if _, err = Restore(source, "/personal/4", entries[0].ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("cross-space restore accepted", err)
	}
	if err = os.WriteFile(original, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Restore(source, scope, entries[0].ID); !errors.Is(err, ErrConflict) {
		t.Fatal("restore overwrites", err)
	}
	if err = os.Rename(original, original+".new"); err != nil {
		t.Fatal(err)
	}
	if _, err = Restore(source, scope, entries[0].ID); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(original)
	if err != nil || string(data) != "original" {
		t.Fatal("restore lost bytes", err)
	}
	if err = TrashFile(source, dir); err == nil {
		t.Fatal("workspace root deletion accepted")
	}
}
func TestTrashRejectsSymlinkRoot(t *testing.T) {
	parent := t.TempDir()
	source := filepath.Join(parent, "files")
	dir := filepath.Join(source, "teams/1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(parent, "trash")); err != nil {
		t.Fatal(err)
	}
	if _, err := TrashList(source, "/teams/1"); err == nil {
		t.Fatal("symlink trash root accepted")
	}
}
