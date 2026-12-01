package command

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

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

// gitDiff shows the repository's own working tree against its last commit, which
// is the part of the picture no home-versus-repository report can show.
func gitDiff(store string, out *os.File) error {
	if _, err := os.Stat(filepath.Join(store, ".git")); err != nil {
		return fmt.Errorf(
			"the store `%s` is not a git repository, so there is no `git diff` to run",
			store,
		)
	}

	cmd := exec.Command("git", "-C", store, "diff")
	cmd.Stdout = out
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return fmt.Errorf("can't run `git diff` in `%s`: %w", store, err)
	}

	return nil
}
