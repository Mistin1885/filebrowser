package workspaces

import (
	"database/sql"
	"errors"
	_ "modernc.org/sqlite"
	"testing"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite", t.TempDir()+"/test.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(`CREATE TABLE users(user_id TEXT PRIMARY KEY,username TEXT); INSERT INTO users VALUES('1','admin'),('2','manager'),('3','member'),('4','outsider')`); err != nil {
		t.Fatal(err)
	}
	store, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store
}
func TestGroupIsolationAndImmediateRevocation(t *testing.T) {
	s := testStore(t)
	a, err := s.Save(1, true, Group{Name: "FDE", Members: []Member{{UserID: 2, Role: Manager}, {UserID: 3, Role: Editor}}})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Save(1, true, Group{Name: "GB300", Members: []Member{{UserID: 3, Role: Viewer}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id   string
		user uint64
		want string
	}{{a.ID, 2, Manager}, {a.ID, 3, Editor}, {b.ID, 3, Viewer}, {a.ID, 4, ""}} {
		role, err := s.Role(tc.id, tc.user)
		if role != tc.want {
			t.Fatalf("role %s: %q, %v", tc.id, role, err)
		}
	}
	a.Members = a.Members[:1]
	a, err = s.Save(1, true, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Role(a.ID, 3); !errors.Is(err, ErrForbidden) {
		t.Fatal("removed user still has access", err)
	}
	a.Name = "Renamed"
	renamed, err := s.Save(1, true, a)
	if err != nil || renamed.ID != a.ID {
		t.Fatal("rename changed identity", err)
	}
	b.Archived = true
	if _, err = s.Save(1, true, b); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Role(b.ID, 3); !errors.Is(err, ErrForbidden) {
		t.Fatal("archived space accessible")
	}
}
func TestManagerCannotEscalateOrChangeMembership(t *testing.T) {
	s := testStore(t)
	g, err := s.Save(1, true, Group{Name: "FDE", Members: []Member{{UserID: 2, Role: Manager}, {UserID: 3, Role: Viewer}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Group){func(g *Group) { g.Name = "other" }, func(g *Group) { g.Archived = true }, func(g *Group) { g.Members[1].Role = Manager }, func(g *Group) { g.Members = g.Members[:1] }, func(g *Group) { g.Members = append(g.Members, Member{UserID: 4, Role: Viewer}) }, func(g *Group) { g.Members[0].Role = Editor }} {
		copy := g
		copy.Members = append([]Member(nil), g.Members...)
		change(&copy)
		if _, err := s.Save(2, false, copy); !errors.Is(err, ErrForbidden) {
			t.Fatalf("manager escalation accepted: %v", err)
		}
	}
	if _, err := s.Save(3, false, g); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary member can manage", err)
	}
	prior := g
	g.Members[1].Role = Editor
	g, err = s.Save(2, false, g)
	if err != nil {
		t.Fatal("manager cannot change editor", err)
	}
	if _, err = s.Save(1, true, prior); !errors.Is(err, ErrConflict) {
		t.Fatal("stale update accepted")
	}
	if _, err = s.Save(2, false, Group{Name: "new"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("manager can create groups")
	}
}
func TestManagementResponseIsScoped(t *testing.T) {
	s := testStore(t)
	for _, g := range []Group{{Name: "Own", Members: []Member{{UserID: 2, Role: Manager}, {UserID: 3, Role: Viewer}}}, {Name: "Other", Members: []Member{{UserID: 4, Role: Manager}, {UserID: 2, Role: Viewer}}}} {
		if _, err := s.Save(1, true, g); err != nil {
			t.Fatal(err)
		}
	}
	groups, err := s.Groups(2, false, true)
	if err != nil || len(groups) != 1 || groups[0].Name != "Own" {
		t.Fatal("manager sees other spaces", groups, err)
	}
	visible, err := s.Groups(2, false, false)
	if err != nil || len(visible) != 2 {
		t.Fatal("multi-group navigation failed", err)
	}
	for _, g := range visible {
		if len(g.Members) > 0 {
			t.Fatal("navigation leaks member directory")
		}
	}
}

func TestDefaultGitHubWorkspaceIsAdminOnlyAndExclusive(t *testing.T) {
	s := testStore(t)
	first, err := s.Save(1, true, Group{Name: "Common", AutoJoinGitHub: true, Members: []Member{{UserID: 2, Role: Manager}}})
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Save(1, true, Group{Name: "Other", Members: []Member{{UserID: 2, Role: Manager}}})
	if err != nil {
		t.Fatal(err)
	}
	second.AutoJoinGitHub = true
	if _, err = s.Save(2, false, second); !errors.Is(err, ErrForbidden) {
		t.Fatalf("manager was allowed to change onboarding: %v", err)
	}
	second, err = s.Save(1, true, second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(1, true, first); !errors.Is(err, ErrConflict) {
		t.Fatalf("switching the default did not invalidate the old editor snapshot: %v", err)
	}
	groups, err := s.Groups(1, true, true)
	if err != nil || len(groups) != 2 || groups[0].AutoJoinGitHub || !groups[1].AutoJoinGitHub {
		t.Fatalf("expected one default space: %+v (%v)", groups, err)
	}
	if role, err := s.Role(first.ID, 2); err != nil || role != Manager {
		t.Fatalf("switching the default altered existing membership: %q (%v)", role, err)
	}
	second.Archived = true
	archived, err := s.Save(1, true, second)
	if err != nil || archived.AutoJoinGitHub {
		t.Fatalf("archiving did not turn off enrollment: %+v (%v)", archived, err)
	}
}
