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
	plan, _, err := buildReport()
	if err != nil {
		return err
	}

	// Nothing is written on purpose: the answer to "what would apply do" has to be
	// safe to ask before deciding to run anything.
	if len(plan) == 0 {
		fmt.Println("0 files")
		return nil
	}

	create, overwrite, identical, err := plan.countByAction()
	if err != nil {
		return err
	}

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
//
// The store it resolved travels back with the plan: a report that asks git about
// the repository asks the one the plan came from, instead of resolving it a
// second time and hoping the answer is the same.
func buildReport() (Plan, string, error) {
	appDir := fs.UserAppDir()
	if appDir == "" {
		return nil, "", errors.New("app directory not found")
	}

	plan, err := BuildStorePlan(appDir)
	if err != nil {
		return nil, "", err
	}

	return plan, appDir, nil
}

// countByAction is how many entries each action covers, for the summary line.
//
// Every action the plan can hold is named here. An action this version does not
// know is an invariant violation, not an unchanged file: counting it as
// identical would report a plan that writes nothing while apply writes.
func (p Plan) countByAction() (create, overwrite, identical int, err error) {
	for _, entry := range p {
		switch entry.Action {
		case ActionCreate:
			create++
		case ActionOverwrite:
			overwrite++
		case ActionIdentical:
			identical++
		default:
			return 0, 0, 0, fmt.Errorf(
				"store entry `%s` holds action %d, which this version does not know",
				entry.Rel,
				int(entry.Action),
			)
		}
	}

	return create, overwrite, identical, nil
}
