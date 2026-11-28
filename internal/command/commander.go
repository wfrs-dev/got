package command

import (
	"fmt"
	"os"

	"github.com/integrii/flaggy"
)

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

	var msg string
	if len(os.Args) >= 2 {
		msg = fmt.Sprintf("Comando %q no encontrado", os.Args[1])
	} else {
		msg = "No se especificó ningún comando"
	}
	flaggy.ShowHelpAndExit(msg)

	return nil
}
