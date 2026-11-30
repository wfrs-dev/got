package command

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wfrs-dev/got/internal/paths"
)

func TestCopyCopiesFileFromHomeIntoRepository(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, home, ".gitconfig", "[user]\n\tname = walter\n")

	cmd := CopyCommand{path: ".gitconfig"}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("CopyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(appDir, ".gitconfig"))
	if err != nil {
		t.Fatalf("reading copied file: %v", err)
	}
	if want := "[user]\n\tname = walter\n"; string(got) != want {
		t.Errorf("copied content = %q, want %q", string(got), want)
	}
}

func TestCopyCopiesDirectoryTree(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, home, ".config/nvim/init.lua", "-- nvim\n")

	cmd := CopyCommand{path: ".config/nvim"}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("CopyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(appDir, ".config", "nvim", "init.lua"))
	if err != nil {
		t.Fatalf("reading copied file: %v", err)
	}
	if want := "-- nvim\n"; string(got) != want {
		t.Errorf("copied content = %q, want %q", string(got), want)
	}
}

func TestCopyRefusesExistingRepositoryFileWithoutForce(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, home, ".gitconfig", "[user]\n\tname = new\n")
	writeHomeFile(t, appDir, ".gitconfig", "[user]\n\tname = old\n")

	cmd := CopyCommand{path: ".gitconfig"}
	err := cmd.Execute()
	if err == nil {
		t.Fatal("CopyCommand.Execute() on an existing repository file = nil, want an error")
	}
	if !strings.Contains(err.Error(), "--force") {
		t.Errorf("error = %q, want it to name the --force flag", err)
	}

	got, err := os.ReadFile(filepath.Join(appDir, ".gitconfig"))
	if err != nil {
		t.Fatalf("reading repository file: %v", err)
	}
	if want := "[user]\n\tname = old\n"; string(got) != want {
		t.Errorf("repository content = %q, want it unchanged as %q", string(got), want)
	}
}

func TestCopyOverwritesExistingRepositoryFileWithForce(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, home, ".gitconfig", "[user]\n\tname = new\n")
	writeHomeFile(t, appDir, ".gitconfig", "[user]\n\tname = old\n")

	cmd := CopyCommand{path: ".gitconfig", force: true}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("CopyCommand.Execute(force) returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(appDir, ".gitconfig"))
	if err != nil {
		t.Fatalf("reading repository file: %v", err)
	}
	if want := "[user]\n\tname = new\n"; string(got) != want {
		t.Errorf("repository content = %q, want it overwritten as %q", string(got), want)
	}
}

func TestCopyFailsWhenHomePathIsMissing(t *testing.T) {
	_, appDir := sandbox(t)

	cmd := CopyCommand{path: ".gitconfig"}
	err := cmd.Execute()
	if err == nil {
		t.Fatal("CopyCommand.Execute(missing source) = nil, want an error")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("error = %q, want it to say the path does not exist", err)
	}

	if _, statErr := os.Stat(filepath.Join(appDir, ".gitconfig")); statErr == nil {
		t.Error("a repository file was created for a missing source")
	}
}

func TestCopyRejectsEscapePath(t *testing.T) {
	_, appDir := sandbox(t)

	cmd := CopyCommand{path: "../../escaped"}
	if err := cmd.Execute(); err == nil {
		t.Fatal("CopyCommand.Execute(escape) = nil, want an error")
	}

	outside := filepath.Join(filepath.Dir(filepath.Dir(appDir)), "escaped")
	if _, err := os.Stat(outside); err == nil {
		t.Errorf("CopyCommand.Execute created %q outside the repository", outside)
	}
}

// Covers the R1-002 gap: copy has no walk that skips the repository's own .git,
// so it has to refuse that path explicitly instead of overwriting the
// repository's config.
func TestCopyForceRefusesRepositoryGitMetadata(t *testing.T) {
	home, appDir := sandbox(t)
	seeded := "[core]\n\trepositoryformatversion = 0\n"
	writeHomeFile(t, home, ".git/config", "[core]\n\trepositoryformatversion = 1\n")
	writeHomeFile(t, appDir, ".git/config", seeded)

	cmd := CopyCommand{path: ".git/config", force: true}
	err := cmd.Execute()
	if err == nil {
		t.Fatal("CopyCommand.Execute(.git/config, force) = nil, want an error")
	}
	if !errors.Is(err, paths.ErrRepoMetadata) {
		t.Errorf("error = %v, want paths.ErrRepoMetadata", err)
	}

	got, err := os.ReadFile(filepath.Join(appDir, ".git", "config"))
	if err != nil {
		t.Fatalf("reading the repository config: %v", err)
	}
	if string(got) != seeded {
		t.Errorf("repository config = %q, want it unchanged as %q", string(got), seeded)
	}
}

func TestCopyForceBreaksHardLinkInsteadOfWritingOutside(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, home, ".gitconfig", "[user]\n\tname = from-home\n")

	outside := filepath.Join(t.TempDir(), "outside.conf")
	if err := os.WriteFile(outside, []byte("OUTSIDE\n"), 0o644); err != nil {
		t.Fatalf("seeding outside file: %v", err)
	}

	repoFile := filepath.Join(appDir, ".gitconfig")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatalf("creating repository: %v", err)
	}
	if err := os.Link(outside, repoFile); err != nil {
		t.Skipf("hard links are not available: %v", err)
	}

	cmd := CopyCommand{path: ".gitconfig", force: true}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("CopyCommand.Execute(force, hard link) returned error: %v", err)
	}

	got, err := os.ReadFile(outside)
	if err != nil {
		t.Fatalf("reading outside file: %v", err)
	}
	if want := "OUTSIDE\n"; string(got) != want {
		t.Errorf("outside file = %q, want it untouched as %q", string(got), want)
	}

	repoBytes, err := os.ReadFile(repoFile)
	if err != nil {
		t.Fatalf("reading repository file: %v", err)
	}
	if want := "[user]\n\tname = from-home\n"; string(repoBytes) != want {
		t.Errorf("repository file = %q, want %q", string(repoBytes), want)
	}
}
