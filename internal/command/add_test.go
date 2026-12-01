package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestAddRejectsEmptyPath(t *testing.T) {
	sandbox(t)

	cmd := AddCommand{path: ""}
	if err := cmd.Execute(); err == nil {
		t.Error("AddCommand.Execute(empty) = nil, want an error")
	}
}
