// Package workspaces owns stable group identities and per-space membership roles.
// The filesystem and existing FileBrowser transport remain authoritative for files.
package workspaces

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrForbidden = errors.New("workspace access denied")
var ErrConflict = errors.New("workspace changed; reload before saving")

const Viewer = "viewer"
const Editor = "editor"
const Manager = "manager"

type Member struct {
	UserID      uint64 `json:"userId,string"`
	Username    string `json:"username"`
	DisplayName string `json:"displayName,omitempty"`
	Role        string `json:"role"`
}
type Group struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Revision       int64    `json:"revision"`
	Archived       bool     `json:"archived"`
	AutoJoinGitHub bool     `json:"autoJoinGitHub,omitempty"`
	Members        []Member `json:"members"`
	Role           string   `json:"role,omitempty"`
}
type Store struct {
	db        *sql.DB
	mu        sync.Mutex
	usageOnce sync.Once
	usage     *UsageService
}

func New(db *sql.DB) (*Store, error) {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS workspace_groups (
 id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE,
 revision INTEGER NOT NULL DEFAULT 1, archived INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE IF NOT EXISTS workspace_members (
 group_id INTEGER NOT NULL REFERENCES workspace_groups(id) ON DELETE CASCADE,
 user_id TEXT NOT NULL, role TEXT NOT NULL CHECK(role IN ('viewer','editor','manager')),
 PRIMARY KEY(group_id,user_id));
 CREATE TABLE IF NOT EXISTS workspace_github_onboarding (
 slot INTEGER PRIMARY KEY CHECK(slot=1),
 group_id INTEGER NOT NULL REFERENCES workspace_groups(id) ON DELETE CASCADE);
 CREATE TABLE IF NOT EXISTS workspace_audit (
 id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL,
 actor TEXT NOT NULL, group_id TEXT NOT NULL, action TEXT NOT NULL);`)
	return &Store{db: db}, err
}

func ValidRole(role string) bool { return role == Viewer || role == Editor || role == Manager }
func (s *Store) Role(groupID string, userID uint64) (string, error) {
	var role string
	err := s.db.QueryRow(`SELECT m.role FROM workspace_members m JOIN workspace_groups g ON g.id=m.group_id JOIN users u ON u.user_id=m.user_id WHERE g.id=? AND m.user_id=? AND g.archived=0`, groupID, strconv.FormatUint(userID, 10)).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrForbidden
	}
	return role, err
}
func (s *Store) Groups(userID uint64, admin, management bool) ([]Group, error) {
	rows, err := s.db.Query(`SELECT g.id,g.name,g.revision,g.archived,o.slot IS NOT NULL FROM workspace_groups g LEFT JOIN workspace_github_onboarding o ON o.group_id=g.id ORDER BY g.name COLLATE NOCASE,g.id`)
	if err != nil {
		return nil, err
	}
	groups := []Group{}
	for rows.Next() {
		var g Group
		if err = rows.Scan(&g.ID, &g.Name, &g.Revision, &g.Archived, &g.AutoJoinGitHub); err != nil {
			rows.Close()
			return nil, err
		}
		groups = append(groups, g)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := []Group{}
	for _, g := range groups {
		role, roleErr := s.Role(g.ID, userID)
		if roleErr != nil && !errors.Is(roleErr, ErrForbidden) {
			return nil, roleErr
		}
		if admin {
			g.Role = Manager
		} else {
			g.Role = role
		}
		if !admin && (role == "" || (management && role != Manager)) {
			continue
		}
		if !management && g.Archived {
			continue
		}
		g.Members = []Member{}
		if management {
			members, err := s.db.Query(`SELECT m.user_id,u.username,m.role FROM workspace_members m JOIN users u ON u.user_id=m.user_id WHERE m.group_id=? ORDER BY u.username`, g.ID)
			if err != nil {
				return nil, err
			}
			for members.Next() {
				var m Member
				if err = members.Scan(&m.UserID, &m.Username, &m.Role); err != nil {
					members.Close()
					return nil, err
				}
				g.Members = append(g.Members, m)
			}
			err = members.Err()
			members.Close()
			if err != nil {
				return nil, err
			}
		}
		result = append(result, g)
	}
	return result, nil
}

// Save is a single compare-and-swap transaction. Managers can change Viewer/Editor
// roles of existing members only; only administrators can appoint/remove managers,
// change group membership, rename a group, or archive it. No operation deletes files.
func (s *Store) Save(actor uint64, admin bool, g Group) (Group, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" || len([]rune(g.Name)) > 80 {
		return g, fmt.Errorf("group name must contain 1–80 characters")
	}
	seen := map[uint64]bool{}
	for _, m := range g.Members {
		if m.UserID == 0 || seen[m.UserID] || !ValidRole(m.Role) {
			return g, fmt.Errorf("invalid or duplicate member")
		}
		seen[m.UserID] = true
	}
	tx, err := s.db.Begin()
	if err != nil {
		return g, err
	}
	defer tx.Rollback()
	if g.ID == "" {
		if !admin {
			return g, ErrForbidden
		}
		res, err := tx.Exec(`INSERT INTO workspace_groups(name) VALUES(?)`, g.Name)
		if err != nil {
			return g, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return g, err
		}
		g.ID = strconv.FormatInt(id, 10)
		g.Revision = 1
	} else {
		var name string
		var revision int64
		var archived, autoJoin bool
		err = tx.QueryRow(`SELECT g.name,g.revision,g.archived,o.slot IS NOT NULL
			FROM workspace_groups g LEFT JOIN workspace_github_onboarding o ON o.group_id=g.id
			WHERE g.id=?`, g.ID).Scan(&name, &revision, &archived, &autoJoin)
		if errors.Is(err, sql.ErrNoRows) {
			return g, ErrForbidden
		}
		if err != nil {
			return g, err
		}
		if revision != g.Revision {
			return g, ErrConflict
		}
		if !admin {
			var actorRole string
			if tx.QueryRow(`SELECT role FROM workspace_members WHERE group_id=? AND user_id=?`, g.ID, strconv.FormatUint(actor, 10)).Scan(&actorRole) != nil || actorRole != Manager || archived {
				return g, ErrForbidden
			}
			if name != g.Name || archived != g.Archived || autoJoin != g.AutoJoinGitHub {
				return g, ErrForbidden
			}
			rows, err := tx.Query(`SELECT user_id,role FROM workspace_members WHERE group_id=?`, g.ID)
			if err != nil {
				return g, err
			}
			old := map[uint64]string{}
			for rows.Next() {
				var id uint64
				var role string
				if err = rows.Scan(&id, &role); err != nil {
					rows.Close()
					return g, err
				}
				old[id] = role
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return g, err
			}
			if len(old) != len(g.Members) {
				return g, ErrForbidden
			}
			for _, m := range g.Members {
				prior, ok := old[m.UserID]
				if !ok || ((prior == Manager || m.Role == Manager) && prior != m.Role) {
					return g, ErrForbidden
				}
			}
		}
		_, err = tx.Exec(`UPDATE workspace_groups SET name=?,archived=?,revision=revision+1 WHERE id=?`, g.Name, g.Archived, g.ID)
		if err != nil {
			return g, err
		}
		g.Revision++
	}
	for _, m := range g.Members {
		var found string
		if tx.QueryRow(`SELECT user_id FROM users WHERE user_id=?`, strconv.FormatUint(m.UserID, 10)).Scan(&found) != nil {
			return g, fmt.Errorf("member account no longer exists")
		}
	}
	if _, err = tx.Exec(`DELETE FROM workspace_members WHERE group_id=?`, g.ID); err != nil {
		return g, err
	}
	for _, m := range g.Members {
		if _, err = tx.Exec(`INSERT INTO workspace_members(group_id,user_id,role) VALUES(?,?,?)`, g.ID, strconv.FormatUint(m.UserID, 10), m.Role); err != nil {
			return g, err
		}
	}
	if admin {
		// Archiving disables enrollment. Changing the default leaves current members in place.
		g.AutoJoinGitHub = g.AutoJoinGitHub && !g.Archived
		if err := saveGitHubOnboarding(tx, g); err != nil {
			return g, err
		}
	}
	if _, err = tx.Exec(`INSERT INTO workspace_audit(at,actor,group_id,action) VALUES(?,?,?,?)`, time.Now().Unix(), strconv.FormatUint(actor, 10), g.ID, "membership/roles updated"); err != nil {
		return g, err
	}
	return g, tx.Commit()
}

// saveGitHubOnboarding replaces the single default space. Bump the old space's
// revision so an open management form cannot silently make it the default again.
func saveGitHubOnboarding(tx *sql.Tx, group Group) error {
	if !group.AutoJoinGitHub {
		_, err := tx.Exec(`DELETE FROM workspace_github_onboarding WHERE group_id=?`, group.ID)
		return err
	}
	if _, err := tx.Exec(`UPDATE workspace_groups SET revision=revision+1
		WHERE id=(SELECT group_id FROM workspace_github_onboarding WHERE slot=1) AND id<>?`, group.ID); err != nil {
		return err
	}
	_, err := tx.Exec(`INSERT INTO workspace_github_onboarding(slot,group_id) VALUES(1,?)
		ON CONFLICT(slot) DO UPDATE SET group_id=excluded.group_id`, group.ID)
	return err
}

// EnrollNewGitHubUser runs in the account creation transaction. A failed grant
// rolls back the account so retrying the first sign-in also retries enrollment.
func EnrollNewGitHubUser(tx *sql.Tx, userID uint64) error {
	var groupID string
	err := tx.QueryRow(`SELECT g.id FROM workspace_github_onboarding o
		JOIN workspace_groups g ON g.id=o.group_id WHERE o.slot=1 AND g.archived=0`).Scan(&groupID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	actor := strconv.FormatUint(userID, 10)
	if _, err := tx.Exec(`INSERT INTO workspace_members(group_id,user_id,role) VALUES(?,?,?)`, groupID, actor, Editor); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE workspace_groups SET revision=revision+1 WHERE id=?`, groupID); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO workspace_audit(at,actor,group_id,action) VALUES(?,?,?,?)`,
		time.Now().Unix(), actor, groupID, "joined on first GitHub sign-in")
	return err
}
