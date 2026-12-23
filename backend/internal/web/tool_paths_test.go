package web

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/state"
	"github.com/gtsteffaniak/filebrowser/backend/internal/utils"
	"github.com/gtsteffaniak/filebrowser/backend/pkg/indexing"
)

func TestToolPathsRespectWorkspaceAndCurrentFolderRules(t *testing.T) {
	root, _, member, _, group := workspaceFixture(t)
	index := indexing.GetIndex("Files")
	scope := "/teams/" + group.ID
	for _, relative := range []string{scope + "/samples", scope + "/restricted", "/teams/other"} {
		if err := os.MkdirAll(filepath.Join(root, relative), 0755); err != nil {
			t.Fatal(err)
		}
		filename := filepath.Join(root, relative, "report.txt")
		if err := os.WriteFile(filename, []byte("sample report"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := state.DenyUser(root, utils.IndexPathFromNormalized(scope+"/restricted/", true), member.Username); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{scope + "/samples/report.txt", true},
		{scope + "/restricted/report.txt", false},
		{"/teams/other/report.txt", false},
	} {
		if got := toolPathVisible(index, scope, scope, member.Username, "", tc.path, false); got != tc.want {
			t.Errorf("tool visibility of %q = %t, want %t", tc.path, got, tc.want)
		}
	}

	opts := &duplicatesOptions{combinedPath: scope + "/", userScope: scope, username: member.Username}
	response := duplicateResponse{Groups: []duplicateGroup{{Count: 2, Files: []*indexing.SearchResult{
		{Path: "samples/report.txt"}, {Path: "restricted/report.txt"},
	}}}}
	if got := visibleDuplicateResults(index, opts, response); len(got.Groups) != 0 {
		t.Fatalf("cache returned a group containing a denied file: %+v", got.Groups)
	}
	if response.Groups[0].Count != 2 {
		t.Fatal("filter mutated the cached response")
	}
}
