package command

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/paths"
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
		fmt.Sprintf("path to file/directory to add, relative to `%s`", homeForHelp()),
	)

	return c.Subcommand
}

func (c AddCommand) IsUsed() bool {
	return c.Used
}

func (c AddCommand) Execute() error {
	// The store is created before the first entry lands in it, which is what the
	// getter used to do as a side effect of being asked for the path.
	if _, err := storeDir(); err != nil {
		return err
	}

	// The repository mirrors the home directory, so the source side of the
	// resolution is the file this command creates. Only that side is resolved:
	// add never touches the home directory, so a home layout whose parents
	// resolve elsewhere must not reject the path.
	src, err := paths.ResolveRepoInput(c.path)
	if err != nil {
		return fmt.Errorf("can't add `%s`: %w", c.path, err)
	}

	// The repository's own `.git` is not a dotfile: creating a file there would
	// leave the repository carrying state it never tracks.
	if paths.IsRepoMetadata(src) {
		return fmt.Errorf("can't add `%s`: %w", c.path, paths.ErrRepoMetadata)
	}

	exists, err := fs.Exists(src)
	if err != nil {
		return fmt.Errorf("can't add `%s`: %w", c.path, err)
	}
	if exists {
		return fmt.Errorf("the file `%s` already exists, no action is taken", c.path)
	}

	if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
		return fmt.Errorf("can't create the directory for `%s`: %w", c.path, err)
	}

	if err := fs.Touch(src); err != nil {
		return fmt.Errorf("the `%s` file couldn't be created: %w", c.path, err)
	}

	return nil
}
