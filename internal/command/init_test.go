package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/integrii/flaggy"
)

// gitRepoExists reports whether dir holds a git repository, which is what every
// init outcome is judged by: a directory alone is not a store.
func gitRepoExists(t *testing.T, dir string) bool {
	t.Helper()

	info, err := os.Stat(filepath.Join(dir, ".git"))

	return err == nil && info.IsDir()
}

// gitOutput runs git in dir and answers with its trimmed stdout, for the few
// assertions that read state back out of a repository.
func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()

	full := append([]string{"-C", dir}, args...)
	out, err := exec.Command("git", full...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}

	return strings.TrimSpace(string(out))
}

// repositoryWithOneFile prepares a real repository outside the sandbox store, so
// a clone has something to fetch over the local filesystem instead of a network.
func repositoryWithOneFile(t *testing.T, rel, content string) string {
	t.Helper()

	isolateGitConfig(t)

	dir := filepath.Join(t.TempDir(), "remote")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating the source repository: %v", err)
	}
	writeHomeFile(t, dir, rel, content)
	gitIn(t, dir, "init", "--quiet")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "--quiet", "-m", "seed")

	return dir
}

// S1: init without --remote creates the store directory and a new repository in
// it, so the configurations that are required can be added there.
func TestInitCreatesTheStoreAndARepository(t *testing.T) {
	requireGit(t)

	_, appDir := sandboxWithoutStore(t)

	out := captureStdout(t, func() {
		if err := (&InitCommand{}).Execute(); err != nil {
			t.Errorf("InitCommand.Execute() returned error: %v", err)
		}
	})

	if want := "initialized a new store at " + appDir + "\n"; out != want {
		t.Errorf("init output = %q, want %q", out, want)
	}
	if !gitRepoExists(t, appDir) {
		t.Errorf("init left no git repository in %s", appDir)
	}
}

// S2: a store directory that exists without a repository gets one in place, and
// the files already in it stay: the directory may already hold configurations.
func TestInitInitializesAnExistingDirectoryWithoutARepository(t *testing.T) {
	requireGit(t)

	_, appDir := sandboxWithoutStore(t)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatalf("creating the store directory: %v", err)
	}
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=vi\n")

	out := captureStdout(t, func() {
		if err := (&InitCommand{}).Execute(); err != nil {
			t.Errorf("InitCommand.Execute() returned error: %v", err)
		}
	})

	if want := "initialized a git repository in " + appDir + "\n"; out != want {
		t.Errorf("init output = %q, want %q", out, want)
	}
	if !gitRepoExists(t, appDir) {
		t.Errorf("init left no git repository in %s", appDir)
	}
	if got, err := os.ReadFile(filepath.Join(appDir, ".bashrc")); err != nil || string(got) != "export EDITOR=vi\n" {
		t.Errorf("init changed the file already in the store: %q, %v", got, err)
	}
}

// S4: an existing repository is reported as a failure and left alone -- no clone,
// no git init, nothing written to stdout, and the exit code tells a script that
// nothing was created.
func TestInitReportsAnExistingRepositoryAndChangesNothing(t *testing.T) {
	requireGit(t)

	_, appDir := sandbox(t)
	committedStore(t, appDir, ".vimrc", "set number\n")
	head := gitOutput(t, appDir, "rev-parse", "HEAD")

	var err error
	out := captureStdout(t, func() {
		err = (&InitCommand{}).Execute()
	})

	if err == nil {
		t.Fatal("InitCommand.Execute() with an existing repository = nil, want an error")
	}
	if !strings.Contains(err.Error(), appDir) {
		t.Errorf("init error = %q, want it to name %q", err, appDir)
	}
	if out != "" {
		t.Errorf("init wrote %q to stdout, want nothing: the report belongs on stderr", out)
	}
	if after := gitOutput(t, appDir, "rev-parse", "HEAD"); after != head {
		t.Errorf("init moved HEAD from %s to %s", head, after)
	}
}

// S3: --remote clones the repository into the store directory.
func TestInitClonesTheRemoteRepository(t *testing.T) {
	requireGit(t)

	source := repositoryWithOneFile(t, ".bashrc", "export EDITOR=vi\n")
	_, appDir := sandboxWithoutStore(t)

	out := captureStdout(t, func() {
		if err := (&InitCommand{remotes: []string{source}}).Execute(); err != nil {
			t.Errorf("InitCommand.Execute(--remote) returned error: %v", err)
		}
	})

	if want := "cloned " + source + " into " + appDir + "\n"; out != want {
		t.Errorf("init output = %q, want %q", out, want)
	}
	if got, err := os.ReadFile(filepath.Join(appDir, ".bashrc")); err != nil || string(got) != "export EDITOR=vi\n" {
		t.Errorf("the clone did not land in the store: %q, %v", got, err)
	}
	if !gitRepoExists(t, appDir) {
		t.Errorf("the clone left no git repository in %s", appDir)
	}
}

// S5: after a clone the snapshots directory is excluded, so `apply` never leaves
// untracked noise in a store that tracks its own dotfiles.
func TestInitExcludesBackupsInTheClone(t *testing.T) {
	requireGit(t)

	source := repositoryWithOneFile(t, ".bashrc", "export EDITOR=vi\n")
	_, appDir := sandboxWithoutStore(t)

	if err := (&InitCommand{remotes: []string{source}}).Execute(); err != nil {
		t.Fatalf("InitCommand.Execute(--remote) returned error: %v", err)
	}

	exclude, err := os.ReadFile(filepath.Join(appDir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatalf("reading the clone's exclude file: %v", err)
	}
	if !strings.Contains(string(exclude), ".got/backups/") {
		t.Errorf("the clone's exclude file = %q, want it to hold the snapshots rule", exclude)
	}
}

// S6: `--remote ""` asks for a clone of nothing, so it is refused instead of
// silently starting a new store; the store is not even created.
func TestInitRefusesAnExplicitlyEmptyRemote(t *testing.T) {
	requireGit(t)

	_, appDir := sandboxWithoutStore(t)

	err := (&InitCommand{remotes: []string{""}}).Execute()
	if err == nil {
		t.Fatal("InitCommand.Execute(--remote=) = nil, want an error")
	}
	if !strings.Contains(err.Error(), "--remote") {
		t.Errorf("init error = %q, want it to name `--remote`", err)
	}
	if _, statErr := os.Stat(appDir); !os.IsNotExist(statErr) {
		t.Errorf("the refused run created %s: %v", appDir, statErr)
	}
}

// The option carries one URL, so a second one is refused instead of one of them
// being picked silently.
func TestInitRefusesTwoRemoteOptions(t *testing.T) {
	requireGit(t)

	_, appDir := sandboxWithoutStore(t)

	err := (&InitCommand{remotes: []string{"https://example.com/a.git", "https://example.com/b.git"}}).Execute()
	if err == nil {
		t.Fatal("InitCommand.Execute() with two remotes = nil, want an error")
	}
	if !strings.Contains(err.Error(), "--remote") {
		t.Errorf("init error = %q, want it to name `--remote`", err)
	}
	if _, statErr := os.Stat(appDir); !os.IsNotExist(statErr) {
		t.Errorf("the refused run created %s: %v", appDir, statErr)
	}
}

// S7: a repository git cannot reach is a failure that names the URL, and it
// leaves no repository behind.
func TestInitReportsAFailedCloneNamingTheURL(t *testing.T) {
	requireGit(t)

	_, appDir := sandboxWithoutStore(t)
	missing := filepath.Join(t.TempDir(), "not-a-repository")

	err := (&InitCommand{remotes: []string{missing}}).Execute()
	if err == nil {
		t.Fatal("InitCommand.Execute() with an unreachable remote = nil, want an error")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("init error = %q, want it to name %q", err, missing)
	}
	if gitRepoExists(t, appDir) {
		t.Errorf("the failed clone left a git repository in %s", appDir)
	}
	if _, statErr := os.Stat(appDir); !os.IsNotExist(statErr) {
		t.Errorf("the failed clone left %s behind: %v", appDir, statErr)
	}

	// The rollback is what makes the command repeatable: the next run starts fresh
	// instead of reporting the partial clone as a store that already exists.
	out := captureStdout(t, func() {
		if rerunErr := (&InitCommand{}).Execute(); rerunErr != nil {
			t.Errorf("init after a failed clone returned error: %v", rerunErr)
		}
	})
	if want := "initialized a new store at " + appDir + "\n"; out != want {
		t.Errorf("the run after a failed clone printed %q, want %q", out, want)
	}
}

// S9: a directory that exists, holds files and is not a repository is refused
// rather than half-cloned into, and it is left exactly as it was.
func TestInitRefusesToCloneIntoANonEmptyDirectory(t *testing.T) {
	requireGit(t)

	source := repositoryWithOneFile(t, ".bashrc", "export EDITOR=vi\n")
	_, appDir := sandboxWithoutStore(t)
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatalf("creating the store directory: %v", err)
	}
	writeHomeFile(t, appDir, "keep.txt", "keep\n")

	err := (&InitCommand{remotes: []string{source}}).Execute()
	if err == nil {
		t.Fatal("InitCommand.Execute() into a non-empty directory = nil, want an error")
	}
	if !strings.Contains(err.Error(), appDir) {
		t.Errorf("init error = %q, want it to name %q", err, appDir)
	}
	if got, readErr := os.ReadFile(filepath.Join(appDir, "keep.txt")); readErr != nil || string(got) != "keep\n" {
		t.Errorf("the refused clone changed the directory: %q, %v", got, readErr)
	}
	if gitRepoExists(t, appDir) {
		t.Errorf("the refused clone left a git repository in %s", appDir)
	}
}

// S8: both spellings of the option bind the same field, which is the only thing
// the parser has to guarantee for the command to see the URL.
func TestInitParsesTheRemoteOptionInBothSpellings(t *testing.T) {
	t.Cleanup(flaggy.ResetParser)

	const url = "https://example.com/dotfiles.git"
	for _, args := range [][]string{
		{"init", "--remote", url},
		{"init", "--remote=" + url},
	} {
		flaggy.ResetParser()

		cmd := &InitCommand{}
		flaggy.AttachSubcommand(cmd.Setup(), 1)
		flaggy.ParseArgs(args)

		if len(cmd.remotes) != 1 || cmd.remotes[0] != url {
			t.Errorf("parsing %v bound remote = %q, want %q", args, cmd.remotes, url)
		}
	}
}

// R1-002 from the native review: a URL that begins with `-` must stay a URL.
// Without the `--` separator git reads it as an option, so an `--upload-pack` or
// `--separate-git-dir` in the value would move git's work outside the store.
func TestInitCloneArgumentsSeparateTheURLFromOptions(t *testing.T) {
	got := cloneArguments("--upload-pack=/tmp/evil", "/store")
	want := []string{"clone", "--", "--upload-pack=/tmp/evil", "/store"}

	if len(got) != len(want) {
		t.Fatalf("cloneArguments = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cloneArguments = %v, want %v", got, want)
		}
	}
}
