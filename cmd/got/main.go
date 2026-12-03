package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/wfrs-dev/got/internal/command"
)

var Version = "0.0.0-dev"

func main() {
	app := command.NewApplication("got", Version)
	app.Description("An ultra-lightweight Dotfiles manager")

	app.AddCommand(&command.InitCommand{})
	app.AddCommand(&command.EditCommand{})
	app.AddCommand(&command.AddCommand{})
	app.AddCommand(&command.CopyCommand{})
	app.AddCommand(&command.ApplyCommand{})
	app.AddCommand(&command.RestoreCommand{})
	app.AddCommand(&command.PruneCommand{})
	app.AddCommand(&command.StatusCommand{})
	app.AddCommand(&command.DiffCommand{})
	app.Setup()

	os.Exit(exitCode(app.Run(), os.Stderr))
}

// exitCode turns Application.Run's result into the process exit code, and writes
// a failure to stderr -- never stdout -- so redirecting a report never swallows
// one. It returns 0 when the command succeeded, 1 when it failed, and 2 when the
// invocation itself was wrong: an unknown or a missing subcommand.
func exitCode(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}

	fmt.Fprintln(stderr, err)

	var usage *command.UsageError
	if errors.As(err, &usage) {
		return 2
	}

	return 1
}
