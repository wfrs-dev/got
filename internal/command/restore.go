package command

import (
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/paths"
	"github.com/wfrs-dev/got/internal/tui"
)

// RestoreCommand puts back what the home directory held before an apply
// overwrote it.
type RestoreCommand struct {
	*flaggy.Subcommand
	snapshot string
	path     string
}

func (c *RestoreCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("restore")
	c.Description = "Restore files the home directory had before an apply overwrote them"

	c.AddPositionalValue(
		&c.snapshot,
		"snapshot",
		1,
		false,
		"name of the backup snapshot to restore; omit it to list the snapshots",
	)
	c.AddPositionalValue(
		&c.path,
		"path",
		2,
		false,
		"file to restore, relative to the home directory; omit it to restore the whole snapshot",
	)

	return c.Subcommand
}

func (c RestoreCommand) IsUsed() bool {
	return c.Used
}

func (c RestoreCommand) Execute() error {
	// The snapshots live in the store, so the store is created before one is
	// looked for.
	if _, err := storeDir(); err != nil {
		return err
	}

	// With no snapshot named, the command answers the question it would otherwise
	// raise: which names exist.
	if c.snapshot == "" {
		return listSnapshots(os.Stdout)
	}

	dir, err := snapshotPath(c.snapshot)
	if err != nil {
		return err
	}

	rels, err := snapshotFiles(dir)
	if err != nil {
		return err
	}
	if len(rels) == 0 {
		return fmt.Errorf("the snapshot `%s` holds no files", c.snapshot)
	}

	if c.path != "" {
		rel, err := matchSnapshotFile(rels, c.path)
		if err != nil {
			return err
		}
		rels = []string{rel}
	}

	return restoreFiles(dir, rels)
}

// restoreTarget is one file of a snapshot together with where it has to land.
type restoreTarget struct {
	rel     string
	home    string
	dest    string
	content []byte
	perm    os.FileMode
}

// restoreFiles resolves every file of the snapshot, snapshots what the home
// directory holds right now, and only then writes.
//
// The restoration is itself an overwrite, so it takes its own snapshot first:
// the same safety net covers a restore that turned out to be the wrong one.
func restoreFiles(snapshotDir string, rels []string) error {
	targets := make([]restoreTarget, 0, len(rels))

	for _, rel := range rels {
		homePath, err := paths.ResolveHome(rel)
		if err != nil {
			return fmt.Errorf("can't restore `%s`: %w", rel, err)
		}

		source := filepath.Join(snapshotDir, rel)

		info, err := os.Stat(source)
		if err != nil {
			return fmt.Errorf("can't restore `%s`: %w", rel, err)
		}

		content, err := os.ReadFile(source)
		if err != nil {
			return fmt.Errorf("can't restore `%s`: %w", rel, err)
		}

		// The bytes land where a symbolic link at the home path points, exactly as
		// they do when apply writes the file, so a `~/.bashrc -> ~/dotfiles` layout
		// stays a link and the target is what gets its old content back.
		dest, err := Entry{Rel: rel, HomePath: homePath}.destination()
		if err != nil {
			return fmt.Errorf("can't restore `%s`: %w", rel, err)
		}

		targets = append(targets, restoreTarget{
			rel:     rel,
			home:    homePath,
			dest:    dest,
			content: content,
			perm:    info.Mode().Perm(),
		})
	}

	if err := snapshotCurrentState(targets); err != nil {
		return err
	}

	for _, target := range targets {
		// The mode comes from the snapshot, not from the file being replaced: the
		// backup is the only record of what the mode used to be.
		if err := writeReplacing(target.dest, target.content, target.perm, target.home); err != nil {
			return err
		}
	}

	fmt.Println(
		tui.Colorize("<blue> restored %d file(s) from %s</>", len(targets), filepath.Base(snapshotDir)),
	)

	return nil
}

// snapshotCurrentState keeps what the home directory holds now for every file the
// restore is about to replace. A file that does not exist yet has nothing to keep.
func snapshotCurrentState(targets []restoreTarget) error {
	current := make([]Entry, 0, len(targets))
	for _, target := range targets {
		if _, err := os.Stat(target.dest); err != nil {
			continue
		}
		current = append(current, Entry{Rel: target.rel, HomePath: target.home})
	}

	if len(current) == 0 {
		return nil
	}

	dir, err := newSnapshotRoot()
	if err != nil {
		return err
	}

	for _, entry := range current {
		if err := entry.backUpTo(dir); err != nil {
			// A half written snapshot is not a safety net, and the home directory
			// has not been touched yet.
			os.RemoveAll(dir)
			return err
		}
	}

	fmt.Println(
		tui.Colorize("<blue> backup of %d file(s) in %s</>", len(current), fs.PrettyPath(dir)),
	)

	return nil
}

// snapshotPath turns the name a user typed into a snapshot directory, refusing
// anything that is not one entry of the backup directory.
func snapshotPath(name string) (string, error) {
	if name != filepath.Base(name) || strings.ContainsRune(name, os.PathSeparator) || name == "." || name == ".." {
		return "", fmt.Errorf("`%s` is not a snapshot name; run `got restore` to list them", name)
	}

	appDir, err := storeDir()
	if err != nil {
		return "", err
	}

	path := filepath.Join(backupRoot(appDir), name)

	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("no such snapshot `%s`; run `got restore` to list them", name)
	}

	return path, nil
}

// snapshotFiles lists the files a snapshot holds, mirrored-path relative and in a
// stable order.
func snapshotFiles(dir string) ([]string, error) {
	var rels []string

	err := filepath.WalkDir(dir, func(path string, d iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rels = append(rels, rel)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("can't read the snapshot `%s`: %w", filepath.Base(dir), err)
	}

	sort.Strings(rels)

	return rels, nil
}

// matchSnapshotFile accepts the path a user typed in either spelling: relative to
// the home directory, or with the `~` the tool prints.
func matchSnapshotFile(rels []string, input string) (string, error) {
	cleaned, err := paths.Clean(input)
	if err != nil {
		return "", fmt.Errorf("can't restore `%s`: %w", input, err)
	}

	for _, rel := range rels {
		if rel == cleaned || rel == input {
			return rel, nil
		}
	}

	return "", fmt.Errorf("the snapshot holds no `%s`; it holds %s", input, strings.Join(rels, ", "))
}

// listSnapshots reports the snapshots that exist, newest last, with the number of
// files each one holds.
func listSnapshots(w io.Writer) error {
	appDir, err := storeDir()
	if err != nil {
		return err
	}

	root := backupRoot(appDir)

	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, iofs.ErrNotExist) {
			fmt.Fprintln(w, "no backups yet: they are taken before apply overwrites a file")
			return nil
		}

		return fmt.Errorf("can't read the backup directory `%s`: %w", root, err)
	}

	count := 0
	for _, entry := range entries {
		// Every directory is listed, as it always was: what got wrote is a snapshot,
		// and whatever else is here is the user's to see. Pruning applies its own
		// rule before it deletes anything.
		if !entry.IsDir() {
			continue
		}

		rels, err := snapshotFiles(filepath.Join(root, entry.Name()))
		if err != nil {
			return err
		}

		fmt.Fprintf(w, "%s  %d file(s)\n", entry.Name(), len(rels))
		count++
	}

	if count == 0 {
		fmt.Fprintln(w, "no backups yet: they are taken before apply overwrites a file")
	}

	return nil
}
