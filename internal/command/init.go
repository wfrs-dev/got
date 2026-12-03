package command

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

// InitCommand creates the store: it clones a repository the user already has, or
// starts a new one to add the configurations that are required to.
//
// It is the only command that decides between cloning and initializing, and the
// only one that refuses because the store is already there: the refusal is a
// failure, so an existing repository is reported on stderr and exits 1.
type InitCommand struct {
	*flaggy.Subcommand
	remotes []string
}

func (c *InitCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("init")
	c.Description = "Create the store: clone a repository, or start a new one"

	// A slice binds one element per occurrence, which is the only way to tell
	// `--remote ""` from no `--remote` at all: a plain string flag leaves the same
	// empty value for both, which would silently turn a request to clone into a new
	// store.
	c.StringSlice(&c.remotes, "", "remote", "Clone this repository URL into the store instead of starting a new one")

	return c.Subcommand
}

func (c InitCommand) Execute() error {
	appDir, err := fs.UserAppDir()
	if err != nil {
		return err
	}

	// An existing repository wins over both remaining paths: a requested clone
	// would find its own files in the way, and a `git init` would rewrite nothing
	// useful, so the answer is that the store is already there. It is reported as a
	// failure so a script can tell "nothing happened" from "it was created".
	if hasRepository(appDir) {
		return fmt.Errorf("a git repository already exists at `%s`", appDir)
	}

	remote, err := c.remoteURL()
	if err != nil {
		return err
	}
	if remote != "" {
		return cloneStore(appDir, remote)
	}

	existed, err := fs.Exists(appDir, true)
	if err != nil {
		return fmt.Errorf("can't read the store directory `%s`: %w", appDir, err)
	}
	if !existed {
		if err := fs.EnsureStore(); err != nil {
			return err
		}
	}

	if err := initializeRepository(appDir); err != nil {
		return err
	}

	// The message names which of the two outcomes happened: a store that was
	// created, or a directory that already held files and gained a repository.
	if existed {
		fmt.Printf("initialized a git repository in %s\n", appDir)

		return nil
	}
	fmt.Printf("initialized a new store at %s\n", appDir)

	return nil
}

func (c InitCommand) IsUsed() bool {
	return c.Used
}

// remoteURL answers with the repository the invocation named, and refuses an
// option given without one. `--remote ""` asks for a clone of nothing: that is a
// mistake a script has to see, not an absent option that starts a new store.
func (c InitCommand) remoteURL() (string, error) {
	switch len(c.remotes) {
	case 0:
		return "", nil
	case 1:
		if c.remotes[0] == "" {
			return "", fmt.Errorf("`--remote` needs a repository URL")
		}

		return c.remotes[0], nil
	default:
		return "", fmt.Errorf("`--remote` was given %d times; give one repository URL", len(c.remotes))
	}
}

// hasRepository reports whether dir already holds a git repository. Only a .git
// directory counts: a .git file is a worktree or submodule pointer, which is not a
// store got created, and it is the same rule excludeStateDir applies.
func hasRepository(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))

	return err == nil && info.IsDir()
}

// cloneStore clones url into the store directory. The directory is created first,
// because git only creates the last element of the path, and it has to be empty
// for the clone to own it: cloning over configurations already copied there would
// either fail halfway or hide them.
func cloneStore(appDir, url string) error {
	if err := fs.EnsureStore(); err != nil {
		return err
	}

	empty, err := isEmptyDir(appDir)
	if err != nil {
		return fmt.Errorf("can't read the store directory `%s`: %w", appDir, err)
	}
	if !empty {
		return fmt.Errorf("can't clone into `%s`: the directory exists and is not empty", appDir)
	}

	// The streams are inherited so git's own progress and its credential prompt
	// reach the terminal, and the environment drops every GIT_* variable that would
	// point the clone somewhere other than the store.
	cmd := exec.Command("git", cloneArguments(url, appDir)...)
	cmd.Env = storeEnvironment()
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		// The directory was empty when the clone started, so everything in it came
		// from this failed clone. Removing it makes the run repeatable: a partial
		// repository left behind would be reported as an existing store by the next
		// `init`, which is the one state the command could not repair.
		if rollbackErr := os.RemoveAll(appDir); rollbackErr != nil {
			return fmt.Errorf(
				"can't clone `%s` into `%s`: %w; the failed clone left a partial directory and it could not be removed: %v",
				url, appDir, err, rollbackErr,
			)
		}

		return fmt.Errorf("can't clone `%s` into `%s`: %w", url, appDir, err)
	}

	// A store that tracks its own dotfiles must not show the snapshots as
	// untracked, which is the rule `apply` already writes into the same file. The
	// clone has already landed, so a failure here is a warning -- the same choice
	// `apply` makes when it cannot write the rule -- and never a reason to report a
	// store that exists as if it had not been created.
	if err := excludeStateDir(appDir); err != nil {
		fmt.Printf("warning: can't exclude the snapshots directory in %s: %v\n", appDir, err)
	}

	fmt.Printf("cloned %s into %s\n", url, appDir)

	return nil
}

// cloneArguments is the git command that clones url into dir. The `--` keeps a
// URL that begins with `-` a URL: without it git reads such a value as an option,
// and an injected `--upload-pack` or `--separate-git-dir` would move git's work
// outside the store.
func cloneArguments(url, dir string) []string {
	return []string{"clone", "--", url, dir}
}

func initializeRepository(dir string) error {
	cmd := exec.Command("git", "init", "--quiet", dir)
	cmd.Env = storeEnvironment()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("can't initialize a git repository in `%s`: %w", dir, err)
	}

	return nil
}

func isEmptyDir(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}

	return len(entries) == 0, nil
}
