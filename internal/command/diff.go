package command

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

// DiffCommand reports the files apply would change, and can hand the content
// question to git instead of reimplementing it.
type DiffCommand struct {
	*flaggy.Subcommand
	git bool
}

func (c *DiffCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("diff")
	c.Description = "Report the files apply would change, and optionally run git diff in the repository"

	c.Bool(&c.git, "g", "git", "Run `git diff` in the repository to show its own uncommitted changes")

	return c.Subcommand
}

func (c DiffCommand) IsUsed() bool {
	return c.Used
}

func (c DiffCommand) Execute() error {
	plan, err := buildReport()
	if err != nil {
		return err
	}

	changed := 0
	for _, entry := range plan {
		if entry.Action == ActionIdentical {
			continue
		}

		// The store entry is named because that is the file the user edits; the
		// home path is what apply would touch.
		fmt.Printf("%-11s %s  <- %s\n", entry.Action.String(), entry.HomePath, entry.Rel)
		changed++
	}
	fmt.Printf("\n%d file(s) would change\n", changed)

	if c.git {
		fmt.Println("\n--- git diff in the repository ---")
		return gitDiff(fs.UserAppDir(), os.Stdout)
	}

	fmt.Println("run `got diff --git` to see the repository's own uncommitted changes with `git diff`")

	return nil
}

// gitDiff shows the repository's own uncommitted changes: everything between the
// working tree and the last commit, staged or not, which is what the flag and the
// README promise.
//
// Plain `git diff` compares the working tree to the index, so a change the user
// already staged would disappear from the report. A repository without a commit
// has no HEAD to compare against, and there the index is compared to the empty
// tree instead: `--cached` keeps that staged work visible.
//
// The environment and the flags are set so the output depends only on the store:
// the variables that select a repository are dropped, since GIT_DIR wins over -C,
// and an external diff driver or a textconv rule is not allowed to render the
// report.
func gitDiff(store string, out *os.File) error {
	if _, err := os.Stat(filepath.Join(store, ".git")); err != nil {
		return fmt.Errorf(
			"the store `%s` is not a git repository, so there is no `git diff` to run",
			store,
		)
	}

	args := []string{"-C", store, "--no-pager", "diff", "--no-ext-diff", "--no-textconv"}
	if hasCommit(store) {
		args = append(args, "HEAD")
	} else {
		// Without a commit the working tree and the index still compare equal for
		// anything staged, so a plain diff reports nothing at all. Against the
		// empty tree the staged content is visible, which is the uncommitted work
		// this report is about.
		args = append(args, "--cached")
	}

	cmd := exec.Command("git", args...)
	cmd.Stdout = out
	cmd.Stderr = os.Stderr
	cmd.Env = storeEnvironment()

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("can't run `git diff` in `%s`: %w", store, err)
	}

	return nil
}

// hasCommit reports whether the repository has a commit to compare against.
func hasCommit(store string) bool {
	cmd := exec.Command("git", "-C", store, "rev-parse", "--verify", "--quiet", "HEAD")
	cmd.Env = storeEnvironment()

	return cmd.Run() == nil
}

// storeEnvironment is the process environment without the variables that point
// git at a repository or an object store other than the one it was given.
func storeEnvironment() []string {
	// A repository selection beats -C, so the store would stop being the subject.
	drop := map[string]bool{
		"GIT_DIR":                          true,
		"GIT_WORK_TREE":                    true,
		"GIT_INDEX_FILE":                   true,
		"GIT_OBJECT_DIRECTORY":             true,
		"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
		"GIT_COMMON_DIR":                   true,
		"GIT_NAMESPACE":                    true,
	}

	env := make([]string, 0, len(os.Environ()))
	for _, entry := range os.Environ() {
		name, _, ok := strings.Cut(entry, "=")
		if ok && drop[name] {
			continue
		}
		env = append(env, entry)
	}

	return env
}
