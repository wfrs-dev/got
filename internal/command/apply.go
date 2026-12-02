package command

import (
	"errors"
	"fmt"
	"os"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

type ApplyCommand struct {
	*flaggy.Subcommand
	dryRun bool
}

func (c *ApplyCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("apply")
	c.Description = fmt.Sprintf(
		"Generate the dotfiles repository files in the `%s` directory",
		fs.UserHomeDir(),
	)

	c.Bool(&c.dryRun, "n", "dry-run", "Print the files that would be written without touching the home directory")

	return c.Subcommand
}

func (c ApplyCommand) IsUsed() bool {
	return c.Used
}

func (c ApplyCommand) Execute() error {
	appDir := fs.UserAppDir()
	if appDir == "" {
		return errors.New("app directory not found")
	}

	// The plan resolves and renders everything before the first write, so a
	// template that cannot render leaves the home directory untouched instead of
	// half applied.
	plan, err := BuildStorePlan(appDir)
	if err != nil {
		return err
	}
	if len(plan) == 0 {
		return errors.New("nothing to do")
	}

	if c.dryRun {
		plan.Report(os.Stdout)
		return nil
	}

	return plan.Apply()
}
