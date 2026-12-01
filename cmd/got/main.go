package main

import (
	"fmt"
	"os"

	"github.com/wfrs-dev/got/internal/command"
)

var Version = "0.0.0-dev"

func main() {
	app := command.NewApplication("got", Version)
	app.Description("An ultra-lightweight Dotfiles manager")

	app.AddCommand(&command.EditCommand{})
	app.AddCommand(&command.AddCommand{})
	app.AddCommand(&command.CopyCommand{})
	app.AddCommand(&command.ApplyCommand{})
	app.AddCommand(&command.RestoreCommand{})
	app.AddCommand(&command.StatusCommand{})
	app.AddCommand(&command.DiffCommand{})
	app.Setup()

	if err := app.Run(); err != nil {
		fmt.Println(err)
		os.Exit(99)
	}
}
