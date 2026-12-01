package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// excludeFile returns the repository's local exclude file, creating the `.git`
// directory that holds it the way `git init` would.
func excludeFile(t *testing.T, appDir string) string {
	t.Helper()

	path := filepath.Join(appDir, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating the git info directory: %v", err)
	}

	return path
}

// readExclude returns the exclude file's content, or an empty string when apply
// did not create it.
func readExclude(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatalf("reading the exclude file: %v", err)
	}

	return string(content)
}

// countExcludeRule is how many lines of the exclude file name the state
// directory, ignoring comments and surrounding spaces.
func countExcludeRule(t *testing.T, content string) int {
	t.Helper()

	count := 0
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == ".got" || line == ".got/" {
			count++
		}
	}

	return count
}

// The backup snapshots live inside the repository, so a repository that tracks
// its own dotfiles would show them as untracked and let them be committed by
// accident. The local exclude file is the repository's own business, so the tool
// writes there instead of touching a tracked .gitignore.
func TestApplyExcludesItsStateDirectoryFromGit(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if got := countExcludeRule(t, readExclude(t, exclude)); got != 1 {
		t.Errorf("state directory rules in the exclude file = %d, want 1", got)
	}
}

// A repository that already ignores the state directory must not grow a second
// rule every time apply runs.
func TestApplyDoesNotRepeatTheExclusion(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)
	if err := os.WriteFile(exclude, []byte(".got/\n"), 0o644); err != nil {
		t.Fatalf("seeding the exclude file: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if got := countExcludeRule(t, readExclude(t, exclude)); got != 1 {
		t.Errorf("state directory rules in the exclude file = %d, want 1", got)
	}
}

// The exclude file is shared with the user's own rules, so a rule that is
// appended has to leave them alone and land on a line of its own.
func TestApplyAppendsTheExclusionWithoutBreakingExistingRules(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)
	if err := os.WriteFile(exclude, []byte("# mine\n*.swp"), 0o644); err != nil {
		t.Fatalf("seeding the exclude file: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	content := readExclude(t, exclude)
	for _, want := range []string{"# mine", "*.swp", ".got/"} {
		if !strings.Contains(content, want) {
			t.Errorf("exclude file = %q, want it to keep %q", content, want)
		}
	}

	// The seeded file had no trailing newline, so a plain append would have
	// produced "*.swp.got/".
	if strings.Contains(content, "*.swp.got/") {
		t.Errorf("exclude file = %q, want the rule on its own line", content)
	}
}

// A store that is not a git repository has no exclude file to write, and the
// backup still has to be taken.
func TestApplyBacksUpWithoutAGitRepository(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	snapshotDir(t, appDir)

	if _, err := os.Stat(filepath.Join(appDir, ".git")); !os.IsNotExist(err) {
		t.Error("apply created a .git directory in a store that is not a repository")
	}
}
