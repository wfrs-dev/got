package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// isolateGitConfig keeps the user's global and system git configuration out of
// the tests: a commit.gpgsign, an excludesfile or a diff driver on the machine
// running them must not change what these tests see.
func isolateGitConfig(t *testing.T) {
	t.Helper()

	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	t.Setenv("GIT_AUTHOR_NAME", "got")
	t.Setenv("GIT_AUTHOR_EMAIL", "got@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "got")
	t.Setenv("GIT_COMMITTER_EMAIL", "got@example.com")
}

// gitIn runs git in dir and fails the test when it does.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	full := append([]string{"-C", dir, "-c", "commit.gpgsign=false"}, args...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// requireGit skips a test that needs the git binary.
func requireGit(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git is not available: %v", err)
	}
}

// committedStore prepares a store that is a git repository with one committed
// file, and returns the path of that file.
func committedStore(t *testing.T, appDir, rel, content string) string {
	t.Helper()

	isolateGitConfig(t)
	writeHomeFile(t, appDir, rel, content)
	gitIn(t, appDir, "init", "--quiet")
	gitIn(t, appDir, "add", ".")
	gitIn(t, appDir, "commit", "--quiet", "-m", "seed")

	return filepath.Join(appDir, rel)
}

// `git diff` alone compares the working tree to the index, so a change the user
// already staged disappeared from the report. `got diff --git` covers the whole
// uncommitted picture, which is what its own wording promises.
func TestDiffGitIncludesStagedChanges(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	file := committedStore(t, appDir, ".vimrc", "set number\n")

	writeHomeFile(t, appDir, ".vimrc", "set number\nset relativenumber\n")
	gitIn(t, appDir, "add", ".vimrc")

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set relativenumber") {
		t.Errorf("diff --git output = %q, want the staged change from %s to be shown", out, file)
	}
}

// GIT_DIR and friends select a repository before any -C is read, so an exported
// one made the command report another repository's changes.
func TestDiffGitIgnoresARepositoryInTheEnvironment(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	committedStore(t, appDir, ".vimrc", "set number\n")
	writeHomeFile(t, appDir, ".vimrc", "set number\nset relativenumber\n")

	// A second repository, with a change of its own, exported through GIT_DIR.
	other := t.TempDir()
	writeHomeFile(t, other, ".other", "before\n")
	gitIn(t, other, "init", "--quiet")
	gitIn(t, other, "add", ".")
	gitIn(t, other, "commit", "--quiet", "-m", "seed")
	writeHomeFile(t, other, ".other", "after\n")

	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) with GIT_DIR exported returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set relativenumber") {
		t.Errorf("diff --git output = %q, want the store's change", out)
	}
	if strings.Contains(out, ".other") {
		t.Errorf("diff --git output = %q, want nothing from the exported repository", out)
	}
}

// The same export, but pointing at a repository with no commit yet: there the
// exported GIT_DIR decides on its own whether the store is compared against its
// own history, so this is the case that proves hasCommit drops it too. A store
// compared against an empty tree reports its committed file as newly added.
func TestDiffGitIgnoresAnUnbornRepositoryInTheEnvironment(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	committedStore(t, appDir, ".vimrc", "set number\n")
	writeHomeFile(t, appDir, ".vimrc", "set number\nset relativenumber\n")

	unborn := t.TempDir()
	gitIn(t, unborn, "init", "--quiet")

	t.Setenv("GIT_DIR", filepath.Join(unborn, ".git"))

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) with an unborn repository exported returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set relativenumber") {
		t.Errorf("diff --git output = %q, want the store's change", out)
	}
	if strings.Contains(out, "+set number") {
		t.Errorf("diff --git output = %q, want the store file compared against its own HEAD, not an empty tree", out)
	}
}

// A diff driver configured by the user decides how `git diff` renders, which
// would turn the report into whatever that driver prints.
func TestDiffGitIgnoresAnExternalDiffDriver(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	committedStore(t, appDir, ".vimrc", "set number\n")
	writeHomeFile(t, appDir, ".vimrc", "set number\nset relativenumber\n")

	config := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(config, []byte("[diff]\n\texternal = /bin/false\n"), 0o600); err != nil {
		t.Fatalf("writing a hostile git config: %v", err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) with an external diff driver returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set relativenumber") {
		t.Errorf("diff --git output = %q, want a unified diff despite the configured driver", out)
	}
}

// A store that has no commit yet is not an error: there is simply no HEAD to
// compare against.
func TestDiffGitOnARepositoryWithoutCommits(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	isolateGitConfig(t)
	writeHomeFile(t, appDir, ".vimrc", "set number\n")
	gitIn(t, appDir, "init", "--quiet")

	if err := (&DiffCommand{git: true}).Execute(); err != nil {
		t.Errorf("DiffCommand.Execute(--git) on a store without commits returned error: %v", err)
	}
}

// A store that was only `git init`ed has no HEAD, and there the plain diff
// compares the working tree to the index: work the user already staged showed up
// as no change at all, which is the state of a freshly created store.
func TestDiffGitShowsStagedChangesWithoutCommits(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	isolateGitConfig(t)
	writeHomeFile(t, appDir, ".vimrc", "set number\n")
	gitIn(t, appDir, "init", "--quiet")
	gitIn(t, appDir, "add", ".vimrc")

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) on a store without commits returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set number") {
		t.Errorf("diff --git output = %q, want the staged file of a store without commits to be shown", out)
	}
}

// Staging is not the end of the story: a store without commits can hold an edit
// that came after the staged bytes, and that edit was the whole point of the
// report. Comparing the index alone printed the stale staged snapshot instead.
func TestDiffGitShowsAnEditMadeAfterStagingWithoutCommits(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	isolateGitConfig(t)
	writeHomeFile(t, appDir, ".vimrc", "set number\n")
	gitIn(t, appDir, "init", "--quiet")
	gitIn(t, appDir, "add", ".vimrc")

	writeHomeFile(t, appDir, ".vimrc", "set number\nset relativenumber\n")

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) on a store without commits returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set relativenumber") {
		t.Errorf("diff --git output = %q, want the edit made after staging", out)
	}
}

// A staged file that is gone from the working tree is not an addition: comparing
// the index to the empty tree reported it as new even though it no longer exists.
func TestDiffGitDoesNotReportADeletedStagedFileWithoutCommits(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	isolateGitConfig(t)
	writeHomeFile(t, appDir, ".bashrc", "export A=1\n")
	gitIn(t, appDir, "init", "--quiet")
	gitIn(t, appDir, "add", ".bashrc")

	if err := os.Remove(filepath.Join(appDir, ".bashrc")); err != nil {
		t.Fatalf("removing the staged file from the working tree: %v", err)
	}

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) on a store without commits returned error: %v", err)
		}
	})

	if strings.Contains(out, "+export A=1") {
		t.Errorf("diff --git output = %q, want nothing about a file that is gone from the working tree", out)
	}
}
