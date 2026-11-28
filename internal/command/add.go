package command

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

type AddCommand struct {
	*flaggy.Subcommand
	path string
}

func (c *AddCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("add")
	c.Description = "Add a file to the dotfiles repository, if the directory does not exist, it will be created"

	c.AddPositionalValue(
		&c.path,
		"path",
		1,
		true,
		fmt.Sprintf("path to file/directory to add, relative to `%s`", fs.UserHomeDir()),
	)

	return c.Subcommand
}

func (c AddCommand) IsUsed() bool {
	return c.Used
}

func (c AddCommand) Execute() error {
	if c.path == "" {
		return errors.New("filename cannot be empty")
	}

	appDir := fs.UserAppDir()
	if appDir == "" {
		return fmt.Errorf("can't add `%s`: AppDir is empty", c.path)
	}

	dest := filepath.Join(appDir, c.path)

	dir := filepath.Dir(dest)
	os.MkdirAll(dir, 0644)

	if ok, err := fs.Exists(dest); !ok {
		if err != nil {
			return fmt.Errorf("the `%s` file could'n be created: %w", c.path, err)
		}

		return fmt.Errorf("the file `%s` already exists, no action is taken", c.path)
	}

	if err := fs.Touch(dest); err != nil {
		return fmt.Errorf("the `%s` file could'n be created: %w", c.path, err)
	}

	return nil
}
