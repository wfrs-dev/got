package command

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

type CopyCommand struct {
	*flaggy.Subcommand
	path  string
	force bool
}

func (c *CopyCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("copy")
	c.Description = "Copy a file or directory to include it in the dotfiles repository"

	c.AddPositionalValue(
		&c.path,
		"path",
		1,
		true,
		fmt.Sprintf("path to file/directory to add, relative to `%s`", fs.UserHomeDir()),
	)

	c.Bool(&c.force, "f", "force", "Force file copying to dotfiles repository, this may overwrite existing files")

	return c.Subcommand
}

func (c CopyCommand) IsUsed() bool {
	return c.Used
}

func (c CopyCommand) Execute() error {
	if c.path == "" {
		return errors.New("path cannot be empty")
	}

	home := fs.UserHomeDir()
	app := fs.UserAppDir()

	if home == "" {
		return errors.New("$HOME directory not found")
	}

	if app == "" {
		return errors.New("APP_DIR not found")
	}

	if ok, _ := fs.Exists(filepath.Join(app, c.path)); ok {
		return fmt.Errorf("the `%s` route already exists in the repository, no action is taken", c.path)
	}

	return fs.Copy(filepath.Join(home, c.path), filepath.Join(app, c.path))
}
