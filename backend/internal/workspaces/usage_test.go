package workspaces

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageNestedTrashOrphansAndNoSymlinkTraversal(t *testing.T) {
	s := testStore(t)
	source := t.TempDir()
	trash := t.TempDir()
	put := func(base, name, data string) {
		t.Helper()
		p := filepath.Join(base, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(source, "personal/1/docs/a.txt", "hello")
	put(source, "personal/1/docs/deep/b.txt", "world!")
	put(source, "personal/999/orphan.txt", "abc")
	put(trash, "personal/1/deleted.data", "trash")
	group, err := s.Save(1, true, Group{Name: "Archived", Archived: true})
	if err != nil {
		t.Fatal(err)
	}
	group.Archived = true
	group, err = s.Save(1, true, group)
	if err != nil {
		t.Fatal(err)
	}
	put(source, "teams/"+group.ID+"/team.txt", "team")
	outside := t.TempDir()
	put(outside, "secret.txt", "must never be counted")
	if err = os.Symlink(outside, filepath.Join(source, "personal/1/escape")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(outside, filepath.Join(source, "personal/2")); err != nil {
		t.Fatal(err)
	}
	snap, err := s.scanUsage(source, trash, 1000, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*UsageSpace{}
	for _, space := range snap.Spaces {
		byID[space.ID] = space
	}
	user := byID["personal/1"]
	if user.Files.Bytes != 11 || user.Files.Files != 2 || user.Trash.Bytes != 5 {
		t.Fatalf("wrong accounting: %+v %+v", user.Files, user.Trash)
	}
	if UsageLookup(user.Files, "docs").Bytes != 11 || UsageLookup(user.Files, "docs/deep").Bytes != 6 {
		t.Fatal("recursive totals incorrect")
	}
	if UsageLookup(user.Files, "escape").Kind != "symlink" || UsageLookup(user.Files, "escape/secret.txt") != nil {
		t.Fatal("followed symlink")
	}
	if !byID["personal/2"].Files.Incomplete || !snap.Incomplete {
		t.Fatal("symlink root should be incomplete")
	}
	if !byID["personal/999"].Orphan || !byID["teams/"+group.ID].Archived {
		t.Fatal("orphan/archived data lost")
	}
	for _, p := range []string{"../docs", "/docs", "docs/../docs", "docs//deep"} {
		if UsageLookup(user.Files, p) != nil {
			t.Fatalf("invalid path accepted: %s", p)
		}
	}
	small, err := s.scanUsage(source, trash, 1, time.Minute)
	if err != nil || !small.Incomplete {
		t.Fatal("scan limit must be explicit", err)
	}
	if _, err = s.scanUsage(filepath.Join(source, "missing"), trash, 100, time.Minute); err == nil {
		t.Fatal("missing source must not publish zero totals")
	}
}
func TestUsageAllocationAndHardLinks(t *testing.T) {
	s := testStore(t)
	source := t.TempDir()
	trash := t.TempDir()
	dir := filepath.Join(source, "personal/1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "sparse")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(8 << 20); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err = os.Link(p, filepath.Join(dir, "hardlink")); err != nil {
		t.Fatal(err)
	}
	snap, err := s.scanUsage(source, trash, 100, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	n := snap.Spaces[0].Files
	if n.Bytes != 16<<20 || n.Files != 2 {
		t.Fatal("logical length mismatch", n)
	}
	a, b := UsageLookup(n, "sparse"), UsageLookup(n, "hardlink")
	if !a.Estimated && (!a.Shared && !b.Shared || a.Allocated+b.Allocated >= 8<<20) {
		t.Fatal("hardlink or sparse allocation incorrect")
	}
}
func TestUsageSnapshotPersistenceAndSingleFlight(t *testing.T) {
	s := testStore(t)
	source := t.TempDir()
	t.Setenv("FILEBROWSER_TRASH_PATH", t.TempDir())
	// Exercise publication without starting a permanent scheduler in the test.
	_, err := s.db.Exec(`CREATE TABLE workspace_usage(id INTEGER PRIMARY KEY,source TEXT,payload BLOB)`)
	if err != nil {
		t.Fatal(err)
	}
	u := &UsageService{source: source, trash: os.Getenv("FILEBROWSER_TRASH_PATH"), store: s}
	u.running = true
	if u.Refresh() {
		t.Fatal("parallel scan accepted")
	}
	u.running = false
	if !u.Refresh() {
		t.Fatal("scan not started")
	}
	deadline := time.Now().Add(5 * time.Second)
	for u.Status().Running && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	status := u.Status()
	if status.Failed || status.Snapshot == nil {
		t.Fatal("snapshot not published")
	}
	var payload []byte
	if err = s.db.QueryRow(`SELECT payload FROM workspace_usage WHERE id=1`).Scan(&payload); err != nil || len(payload) == 0 {
		t.Fatal("snapshot not persisted", err)
	}
	previous := status.Snapshot
	u.source = filepath.Join(source, "missing")
	u.Refresh()
	for u.Status().Running && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !u.Status().Failed || u.Status().Snapshot != previous {
		t.Fatal("failed scan replaced good snapshot")
	}
}
