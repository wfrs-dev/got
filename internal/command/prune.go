package command

import (
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
)

// defaultKeep is how many snapshots a run keeps when --keep is not given.
const defaultKeep = 10

// PruneCommand removes the snapshots apply and restore leave behind, keeping the
// newest ones. It is the only thing that removes a snapshot: no other command
// prunes, and nothing prunes on a schedule or on its own.
type PruneCommand struct {
	*flaggy.Subcommand

	// keep is the number of snapshots to leave behind. Setup seeds it with
	// defaultKeep before the flag is bound, so a run without --keep keeps ten and
	// help prints the default; a value below one still keeps the newest snapshot.
	keep   int
	dryRun bool
}

func (c *PruneCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("prune")
	c.Description = "Remove old backup snapshots, keeping the newest ones"

	if c.keep == 0 {
		c.keep = defaultKeep
	}

	c.Int(
		&c.keep,
		"k",
		"keep",
		"Number of newest snapshots to keep; the newest is kept whatever this says",
	)
	c.Bool(&c.dryRun, "n", "dry-run", "Print the snapshots that would be removed instead of removing them")

	return c.Subcommand
}

func (c PruneCommand) IsUsed() bool {
	return c.Used
}

func (c PruneCommand) Execute() error {
	// The backup directory is built from the application directory, and without
	// one the path would be relative: a prune must never guess where the
	// snapshots are.
	if fs.UserAppDir() == "" {
		return errors.New("app directory not found")
	}

	return pruneSnapshots(os.Stdout, backupRoot(), c.keptCount(), c.dryRun)
}

// keptCount is how many snapshots a run leaves behind. The newest one is always
// among them, because it is the one a restore reaches for, so a --keep below one
// still keeps it.
func (c PruneCommand) keptCount() int {
	if c.keep < 1 {
		return 1
	}

	return c.keep
}

// pruneSnapshots removes every snapshot older than the newest keep, or reports
// what it would remove when dryRun is set.
//
// Only a directory whose name got wrote is a snapshot; anything else in the
// backup directory belongs to someone else, so it is reported and left alone, and
// it does not count towards keep either. Nothing is reached through a symbolic
// link: os.ReadDir reports a link as a link, so a directory that is one is never
// a candidate.
func pruneSnapshots(w io.Writer, root string, keep int, dryRun bool) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, iofs.ErrNotExist) {
			fmt.Fprintln(w, "nothing to prune: no snapshots yet")
			return nil
		}

		return fmt.Errorf("can't read the backup directory `%s`: %w", root, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !isSnapshotName(entry.Name()) {
			fmt.Fprintf(w, "ignored %s (not a snapshot)\n", entry.Name())
			continue
		}

		names = append(names, entry.Name())
	}

	if len(names) == 0 {
		fmt.Fprintln(w, "nothing to prune: no snapshots yet")
		return nil
	}

	// A name carries the moment its snapshot was taken, so sorting the names puts
	// them in age order and the newest snapshot is the last one.
	sort.Strings(names)

	if len(names) <= keep {
		fmt.Fprintf(w, "nothing to prune: %d snapshot(s), all kept\n", len(names))
		return nil
	}

	removed := names[:len(names)-keep]

	for _, name := range removed {
		files, err := snapshotFiles(filepath.Join(root, name))
		if err != nil {
			return err
		}

		if dryRun {
			fmt.Fprintf(w, "would remove %s (%d file(s))\n", name, len(files))
			continue
		}

		if err := os.RemoveAll(filepath.Join(root, name)); err != nil {
			return fmt.Errorf("can't remove the snapshot `%s`: %w", name, err)
		}

		fmt.Fprintf(w, "removed %s (%d file(s))\n", name, len(files))
	}

	verb := "removed"
	if dryRun {
		verb = "would remove"
	}
	fmt.Fprintf(w, "%s %d snapshot(s), %d kept\n", verb, len(removed), len(names)-len(removed))

	return nil
}
