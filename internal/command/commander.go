package command

import (
	"fmt"
	"os"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

// UsageError reports that the invocation itself was wrong -- the subcommand is
// unknown or missing -- as opposed to a command that ran and failed. The caller
// uses it to choose the process exit code.
type UsageError struct {
	Message string
}

func (e *UsageError) Error() string {
	return e.Message
}

// homeForHelp is the home directory a flag description names. Help text is
// printed before any command runs, so an unresolvable home must not fail the
// invocation: the command reports the same failure when it runs.
func homeForHelp() string {
	home, err := fs.UserHomeDir()
	if err != nil {
		return ""
	}

	return home
}

type Commander interface {
	Setup() *flaggy.Subcommand
	Execute() error
	IsUsed() bool
}

type Application struct {
	commands []Commander
	name     string
	version  string
}

func NewApplication(name, version string) *Application {
	flaggy.SetName(name)
	flaggy.SetVersion(version)
	return &Application{
		commands: make([]Commander, 0),
	}
}

func (app *Application) Description(desc string) *Application {
	flaggy.SetDescription(desc)

	return app
}

func (app *Application) AddCommand(cmd Commander) {
	app.commands = append(app.commands, cmd)
}

func (app *Application) Setup() *Application {
	for _, cmd := range app.commands {
		flaggy.AttachSubcommand(cmd.Setup(), 1)
	}

	flaggy.Parse()

	return app
}

func (app *Application) Run() error {
	for _, cmd := range app.commands {
		if cmd.IsUsed() {
			return cmd.Execute()
		}
	}

	// No subcommand matched: the invocation is what failed, not a command.
	if len(os.Args) >= 2 {
		return &UsageError{Message: fmt.Sprintf("command %q not found", os.Args[1])}
	}

	return &UsageError{Message: "no command given; try `got --help`"}
}
