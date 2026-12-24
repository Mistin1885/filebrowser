package workspaces

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Usage snapshots contain metadata only. Each scan publishes atomically, so
// readers can continue browsing the previous snapshot while a scan is running.
type UsageNode struct {
	Path       string       `json:"path"`
	Name       string       `json:"name"`
	Kind       string       `json:"kind"`
	Bytes      int64        `json:"bytes"`
	Allocated  int64        `json:"allocated"`
	Files      int64        `json:"files"`
	Modified   int64        `json:"modified"`
	Incomplete bool         `json:"incomplete"`
	Estimated  bool         `json:"estimated"`
	Shared     bool         `json:"shared"`
	Children   []*UsageNode `json:"children,omitempty"`
}
type UsageSpace struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Archived bool       `json:"archived"`
	Orphan   bool       `json:"orphan"`
	Files    *UsageNode `json:"files"`
	Trash    *UsageNode `json:"trash"`
}
type UsageSnapshot struct {
	At         time.Time     `json:"at"`
	Spaces     []*UsageSpace `json:"spaces"`
	DiskTotal  uint64        `json:"diskTotal"`
	DiskFree   uint64        `json:"diskFree"`
	DiskKnown  bool          `json:"diskKnown"`
	Incomplete bool          `json:"incomplete"`
}
type UsageService struct {
	mu            sync.RWMutex
	source, trash string
	store         *Store
	snapshot      *UsageSnapshot
	running       bool
	failed        bool
}
type UsageStatus struct {
	Snapshot *UsageSnapshot `json:"snapshot"`
	Running  bool           `json:"running"`
	Failed   bool           `json:"failed"`
}

// StartUsage is idempotent. The configured source, never a request path, is the
// scan boundary. The process owns the scheduler for its lifetime.
func (s *Store) StartUsage(source string) *UsageService {
	s.usageOnce.Do(func() {
		trash := os.Getenv("FILEBROWSER_TRASH_PATH")
		if trash == "" {
			trash = filepath.Join(filepath.Dir(source), "trash")
		}
		u := &UsageService{source: source, trash: trash, store: s}
		_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS workspace_usage (id INTEGER PRIMARY KEY CHECK(id=1), source TEXT NOT NULL, payload BLOB NOT NULL)`)
		if err == nil {
			var data []byte
			if s.db.QueryRow(`SELECT payload FROM workspace_usage WHERE id=1 AND source=?`, source+"\n"+trash).Scan(&data) == nil {
				var snap UsageSnapshot
				if json.Unmarshal(data, &snap) == nil {
					u.snapshot = &snap
				}
			}
		}
		s.usage = u
		go func() {
			status := u.Status()
			if status.Snapshot == nil || time.Since(status.Snapshot.At) > time.Hour {
				u.Refresh()
			}
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for range ticker.C {
				u.Refresh()
			}
		}()
	})
	return s.usage
}
func (u *UsageService) Status() UsageStatus {
	u.mu.RLock()
	defer u.mu.RUnlock()
	return UsageStatus{u.snapshot, u.running, u.failed}
}
func (u *UsageService) Refresh() bool {
	u.mu.Lock()
	if u.running {
		u.mu.Unlock()
		return false
	}
	u.running = true
	u.failed = false
	u.mu.Unlock()
	go func() {
		snap, err := u.store.scanUsage(u.source, u.trash, 250000, 10*time.Minute)
		if err == nil {
			var data []byte
			data, err = json.Marshal(snap)
			if err == nil {
				_, err = u.store.db.Exec(`INSERT INTO workspace_usage(id,source,payload) VALUES(1,?,?) ON CONFLICT(id) DO UPDATE SET source=excluded.source,payload=excluded.payload`, u.source+"\n"+u.trash, data)
			}
		}
		u.mu.Lock()
		defer u.mu.Unlock()
		if err == nil {
			u.snapshot = snap
		}
		u.failed = err != nil
		u.running = false
	}()
	return true
}

// Open each level without following symbolic links, and verify its identity
// after opening. os.Root also confines resolution if a directory is replaced
// during the scan. All handles are short lived; file contents are never opened.
func usageSubroot(root *os.Root, name string) (*os.Root, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fs.ErrInvalid
	}
	child, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	after, err := child.Stat(".")
	if err != nil || !os.SameFile(info, after) {
		child.Close()
		return nil, fs.ErrInvalid
	}
	return child, nil
}
func usageRoot(base, relative string) (*os.Root, error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(relative, "/") {
		next, e := usageSubroot(root, part)
		root.Close()
		if e != nil {
			return nil, e
		}
		root = next
	}
	return root, nil
}

type usageWalker struct {
	remaining int
	deadline  time.Time
	seen      map[string]bool
}

func (w *usageWalker) walk(root *os.Root, name, relative string, depth int) *UsageNode {
	n := &UsageNode{Name: name, Path: relative, Kind: "folder"}
	if w.remaining <= 0 || depth > 128 || time.Now().After(w.deadline) {
		n.Incomplete = true
		return n
	}
	w.remaining--
	info, err := root.Lstat(name)
	if err != nil {
		n.Incomplete = true
		return n
	}
	n.Modified = info.ModTime().Unix()
	if info.Mode()&os.ModeSymlink != 0 {
		n.Kind = "symlink"
		return n
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		n.Kind = "special"
		return n
	}
	allocated, estimated, nameKey := usageAllocation(info)
	n.Allocated = allocated
	n.Estimated = estimated
	if nameKey != "" && !info.IsDir() {
		if w.seen[nameKey] {
			n.Allocated = 0
			n.Shared = true
		} else {
			w.seen[nameKey] = true
		}
	}
	if !info.IsDir() {
		n.Kind = "file"
		n.Bytes = info.Size()
		n.Files = 1
		return n
	}
	var dir *os.Root
	if name == "." {
		dir = root
	} else {
		dir, err = usageSubroot(root, name)
		if err != nil {
			n.Incomplete = true
			return n
		}
		defer dir.Close()
	}
	f, err := dir.Open(".")
	if err != nil {
		n.Incomplete = true
		return n
	}
	defer f.Close()
	for {
		entries, e := f.ReadDir(256)
		for _, entry := range entries {
			if w.remaining <= 0 || time.Now().After(w.deadline) {
				n.Incomplete = true
				return n
			}
			child := w.walk(dir, entry.Name(), path.Join(relative, entry.Name()), depth+1)
			n.Children = append(n.Children, child)
			n.Bytes += child.Bytes
			n.Allocated += child.Allocated
			n.Files += child.Files
			n.Incomplete = n.Incomplete || child.Incomplete
			n.Estimated = n.Estimated || child.Estimated
		}
		if e != nil {
			if !errors.Is(e, io.EOF) {
				n.Incomplete = true
			}
			break
		}
	}
	return n
}

// UsageCatalog returns registered spaces even when they have no directory yet.
// UsageSpace looks up a team from its canonical usage ID.
func (s *Store) UsageSpace(space string) (*UsageSpace, error) {
	id, ok := strings.CutPrefix(space, "teams/")
	if !ok {
		return nil, nil
	}
	group := &UsageSpace{ID: space, Kind: "teams"}
	err := s.db.QueryRow("SELECT name, archived FROM workspace_groups WHERE id = ?", id).Scan(&group.Name, &group.Archived)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return group, err
}

func (s *Store) UsageCatalog() (map[string]*UsageSpace, error) {
	catalog := map[string]*UsageSpace{}
	for _, kind := range []string{"personal", "teams"} {
		query := `SELECT user_id,username,0 FROM users ORDER BY user_id`
		if kind == "teams" {
			query = `SELECT id,name,archived FROM workspace_groups ORDER BY id`
		}
		rows, err := s.db.Query(query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, name string
			var archived bool
			if err = rows.Scan(&id, &name, &archived); err != nil {
				rows.Close()
				return nil, err
			}
			catalog[kind+"/"+id] = &UsageSpace{ID: kind + "/" + id, Name: name, Kind: kind, Archived: archived}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return catalog, nil
}

func (s *Store) scanUsage(source, trash string, limit int, timeout time.Duration) (*UsageSnapshot, error) {
	sourceRoot, err := os.OpenRoot(source)
	if err != nil {
		return nil, err
	}
	defer sourceRoot.Close()
	snap := &UsageSnapshot{At: time.Now().UTC(), Spaces: []*UsageSpace{}}
	catalog, err := s.UsageCatalog()
	if err != nil {
		return nil, err
	}
	for _, kind := range []string{"personal", "teams"} {
		// Discover orphan directories, including trash for deleted accounts/groups.
		for _, base := range []string{source, trash} {
			root, err := usageRoot(base, kind)
			if err != nil {
				if !os.IsNotExist(err) {
					snap.Incomplete = true
				}
				continue
			}
			f, e := root.Open(".")
			if e != nil {
				root.Close()
				snap.Incomplete = true
				continue
			}
			for {
				entries, e := f.ReadDir(256)
				for _, entry := range entries {
					key := kind + "/" + entry.Name()
					if _, ok := catalog[key]; !ok {
						if len(catalog) >= limit {
							snap.Incomplete = true
							break
						}
						catalog[key] = &UsageSpace{ID: key, Name: entry.Name(), Kind: kind, Orphan: true}
					}
				}
				if len(catalog) >= limit {
					snap.Incomplete = true
					break
				}
				if e != nil {
					if e != io.EOF {
						snap.Incomplete = true
					}
					break
				}
			}
			f.Close()
			root.Close()
		}
	}
	keys := make([]string, 0, len(catalog))
	for key := range catalog {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	walker := usageWalker{remaining: limit, deadline: time.Now().Add(timeout), seen: map[string]bool{}}
	for _, key := range keys {
		space := catalog[key]
		for i, base := range []string{source, trash} {
			node := &UsageNode{Kind: "folder", Name: "", Path: ""}
			root, err := usageRoot(base, key)
			if err == nil {
				node = walker.walk(root, ".", "", 0)
				root.Close()
			} else if !os.IsNotExist(err) {
				node.Incomplete = true
			}
			if i == 0 {
				space.Files = node
			} else {
				space.Trash = node
			}
			snap.Incomplete = snap.Incomplete || node.Incomplete
		}
		snap.Spaces = append(snap.Spaces, space)
	}
	snap.DiskTotal, snap.DiskFree, snap.DiskKnown = usageDiskRoot(sourceRoot)
	return snap, nil
}

// SpaceDiskTotal returns the capacity of the volume holding this workspace.
func SpaceDiskTotal(source, scope string) (uint64, bool) {
	root, err := usageRoot(source, strings.TrimPrefix(scope, "/"))
	if err != nil {
		return 0, false
	}
	defer root.Close()
	total, _, known := usageDiskRoot(root)
	return total, known
}

// Lookup only traverses the immutable metadata tree. It cannot access a host
// path, even if an administrator sends a crafted URL.
func UsageLookup(root *UsageNode, relative string) *UsageNode {
	if relative == "" {
		return root
	}
	if path.Clean(relative) != relative || strings.HasPrefix(relative, "/") {
		return nil
	}
	n := root
	for _, part := range strings.Split(relative, "/") {
		if part == ".." || part == "." {
			return nil
		}
		var next *UsageNode
		for _, child := range n.Children {
			if child.Name == part {
				next = child
				break
			}
		}
		if next == nil {
			return nil
		}
		n = next
	}
	return n
}
