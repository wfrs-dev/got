package command

import (
	"fmt"
	"os"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/paths"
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
		fmt.Sprintf("path to file/directory to add, relative to `%s`", homeForHelp()),
	)

	c.Bool(&c.force, "f", "force", "Force file copying to dotfiles repository, this may overwrite existing files")

	return c.Subcommand
}

func (c CopyCommand) IsUsed() bool {
	return c.Used
}

func (c CopyCommand) Execute() error {
	// The destination is inside the store, so it is created before the path is
	// resolved inside it.
	if _, err := storeDir(); err != nil {
		return err
	}

	// copy moves data the other way: the home directory holds the live file and
	// the repository receives the mirror.
	repoPath, homePath, err := paths.ResolveInput(c.path)
	if err != nil {
		return fmt.Errorf("can't copy `%s`: %w", c.path, err)
	}

	// apply skips the repository's own `.git` while it walks; copy takes a
	// single path, so the guard is explicit here. Overwriting `.git/config`
	// would point the repository at a different remote or corrupt its state.
	if paths.IsRepoMetadata(repoPath) {
		return fmt.Errorf("can't copy `%s`: %w", c.path, paths.ErrRepoMetadata)
	}

	inHome, err := fs.Exists(homePath)
	if err != nil {
		return fmt.Errorf("can't copy `%s`: %w", c.path, err)
	}
	if !inHome {
		return fmt.Errorf("`%s` does not exist in the home directory, nothing to copy", c.path)
	}

	inRepo, err := fs.Exists(repoPath)
	if err != nil {
		return fmt.Errorf("can't copy `%s`: %w", c.path, err)
	}
	if inRepo && !c.force {
		return fmt.Errorf("the `%s` route already exists in the repository, use --force to overwrite it", c.path)
	}

	// Replacing the destination has to break any hard link to it: a hard link
	// shares its inode with a file outside the repository, so truncating it in
	// place would write the home file's bytes into that outside file.
	if c.force {
		if info, err := os.Lstat(repoPath); err == nil && !info.IsDir() {
			if err := os.Remove(repoPath); err != nil {
				return fmt.Errorf("can't replace `%s`: %w", c.path, err)
			}
		}
	}

	return fs.Copy(homePath, repoPath)
}
