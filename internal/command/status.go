package command

import (
	"errors"
	"fmt"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

// StatusCommand reports what apply would do, without doing it.
type StatusCommand struct {
	*flaggy.Subcommand
}

func (c *StatusCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("status")
	c.Description = "Report what apply would do for every file in the dotfiles repository"

	return c.Subcommand
}

func (c StatusCommand) IsUsed() bool {
	return c.Used
}

func (c StatusCommand) Execute() error {
	plan, err := buildReport()
	if err != nil {
		return err
	}

	// Nothing is written on purpose: the answer to "what would apply do" has to be
	// safe to ask before deciding to run anything.
	if len(plan) == 0 {
		fmt.Println("0 files")
		return nil
	}

	create, overwrite, identical := plan.countByAction()
	for _, entry := range plan {
		// The store entry is named because that is the file the user edits; the
		// home path is what apply would touch. diff uses the same line so a
		// template's own name, which never reaches $HOME, stays visible.
		fmt.Printf("%-11s %s  <- %s\n", entry.Action.String(), entry.HomePath, entry.Rel)
	}
	fmt.Printf("%d file(s): %d to create, %d to overwrite, %d unchanged\n", len(plan), create, overwrite, identical)

	return nil
}

// buildReport is the plan both reporting commands read, and the only place they
// share. Building it renders every template in memory, so a store that cannot be
// applied cannot be reported either.
func buildReport() (Plan, error) {
	appDir := fs.UserAppDir()
	if appDir == "" {
		return nil, errors.New("app directory not found")
	}

	return BuildStorePlan(appDir)
}

// countByAction is how many entries each action covers, for the summary line.
func (p Plan) countByAction() (create, overwrite, identical int) {
	for _, entry := range p {
		switch entry.Action {
		case ActionCreate:
			create++
		case ActionOverwrite:
			overwrite++
		default:
			identical++
		}
	}

	return create, overwrite, identical
}
