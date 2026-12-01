package command

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wfrs-dev/got/internal/paths"
)

func TestAddCreatesMissingFileInRepository(t *testing.T) {
	_, appDir := sandbox(t)

	cmd := AddCommand{path: ".gitconfig"}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("AddCommand.Execute() returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(appDir, ".gitconfig")); err != nil {
		t.Errorf("the file was not created in the repository: %v", err)
	}
}

func TestAddCreatesParentDirectoriesGuaranteeingTraversal(t *testing.T) {
	_, appDir := sandbox(t)

	cmd := AddCommand{path: ".config/nvim/init.lua"}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("AddCommand.Execute() returned error: %v", err)
	}

	info, err := os.Stat(filepath.Join(appDir, ".config", "nvim"))
	if err != nil {
		t.Fatalf("the parent directory was not created: %v", err)
	}
	if info.Mode().Perm()&0o100 == 0 {
		t.Errorf("created directory mode = %v, want the owner execute bit set", info.Mode().Perm())
	}
}

func TestAddRefusesExistingFileAndLeavesItUntouched(t *testing.T) {
	_, appDir := sandbox(t)

	abs := filepath.Join(appDir, ".gitconfig")
	if err := os.WriteFile(abs, []byte("[user]\n\tname = walter\n"), 0o644); err != nil {
		t.Fatalf("seeding repository file: %v", err)
	}
	before, err := os.Stat(abs)
	if err != nil {
		t.Fatalf("stating seeded file: %v", err)
	}

	cmd := AddCommand{path: ".gitconfig"}
	err = cmd.Execute()
	if err == nil {
		t.Fatal("AddCommand.Execute() on an existing file = nil, want an error")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Errorf("error = %q, want it to mention that the file already exists", err)
	}

	got, err := os.ReadFile(abs)
	if err != nil {
		t.Fatalf("reading seeded file: %v", err)
	}
	if want := "[user]\n\tname = walter\n"; string(got) != want {
		t.Errorf("existing file content = %q, want it unchanged as %q", string(got), want)
	}
	after, err := os.Stat(abs)
	if err != nil {
		t.Fatalf("stating seeded file after the call: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("existing file was modified, want it left untouched")
	}
}

func TestAddRejectsEscapePathAndWritesNothing(t *testing.T) {
	_, appDir := sandbox(t)

	cmd := AddCommand{path: "../../escaped"}
	if err := cmd.Execute(); err == nil {
		t.Fatal("AddCommand.Execute(escape) = nil, want an error")
	}

	// The repository lives at <root>/data/uchi, so "../../escaped" would land at
	// <root>/escaped, outside both the repository and the home directory.
	outside := filepath.Join(filepath.Dir(filepath.Dir(appDir)), "escaped")
	if _, err := os.Stat(outside); err == nil {
		t.Errorf("AddCommand.Execute created %q outside the repository", outside)
	}
}

// Covers the R4-001 regression: add writes only the repository side, so a home
// parent that resolves outside the tree must not block it.
func TestAddCreatesFileWhenHomeParentIsSymlinkedOutside(t *testing.T) {
	home, appDir := sandbox(t)

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	cmd := AddCommand{path: ".config/newfile"}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("AddCommand.Execute(symlinked home parent) returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(appDir, ".config", "newfile")); err != nil {
		t.Errorf("the file was not created in the repository: %v", err)
	}

	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatalf("reading the link target: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("add wrote %d entries outside the home directory", len(entries))
	}
}

// Covers the R1-002 sibling: add writes inside the repository, so it must refuse
// the repository's own .git just as copy does.
func TestAddRefusesRepositoryGitMetadata(t *testing.T) {
	_, appDir := sandbox(t)

	err := AddCommand{path: ".git/hooks/pre-push"}.Execute()
	if !errors.Is(err, paths.ErrRepoMetadata) {
		t.Fatalf("error = %v, want paths.ErrRepoMetadata", err)
	}

	if _, err := os.Stat(filepath.Join(appDir, ".git", "hooks", "pre-push")); !os.IsNotExist(err) {
		t.Error("add wrote inside the repository's own .git directory")
	}
}

func TestAddRejectsEmptyPath(t *testing.T) {
	sandbox(t)

	cmd := AddCommand{path: ""}
	if err := cmd.Execute(); err == nil {
		t.Error("AddCommand.Execute(empty) = nil, want an error")
	}
}
