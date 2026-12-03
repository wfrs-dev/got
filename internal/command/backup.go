package command

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"time"
)

// backupRoot is the directory that holds one snapshot per run which overwrote
// something. It lives in the repository's own state directory rather than in the
// home directory, so the mirror keeps being exactly what the repository says it
// is, and buildPlan skips that directory so a backup is never deployed.
func backupRoot(appDir string) string {
	return filepath.Join(appDir, stateDirName, "backups")
}

// overwriteCount is how many destinations the run replaces, which is what the
// backup announcement reports.
func (p Plan) overwriteCount() int {
	count := 0
	for _, entry := range p {
		if entry.Action == ActionOverwrite {
			count++
		}
	}

	return count
}

// snapshot copies the previous content of every destination the plan overwrites
// into a fresh directory and returns that directory, or an empty string when the
// plan overwrites nothing.
//
// The whole run is preserved before the first write, so a backup that cannot be
// taken stops the run while the home directory is still untouched. The other
// order would leave a run that has already replaced some files with no snapshot
// of them.
func (p Plan) snapshot() (string, error) {
	var overwrites []Entry
	for _, entry := range p {
		if entry.Action == ActionOverwrite {
			overwrites = append(overwrites, entry)
		}
	}
	if len(overwrites) == 0 {
		return "", nil
	}

	dir, err := newSnapshotRoot()
	if err != nil {
		return "", err
	}

	for _, entry := range overwrites {
		if err := entry.backUpTo(dir); err != nil {
			// A half written snapshot is not a safety net, and leaving it behind
			// would suggest a restore that does not exist.
			os.RemoveAll(dir)
			return "", err
		}
	}

	return dir, nil
}

// snapshotStampLayout is how a snapshot directory's name starts: the moment it
// was taken, down to the second. newSnapshotRoot writes it and isSnapshotName
// reads it back, so the two cannot drift apart.
const snapshotStampLayout = "20060102-150405"

// isSnapshotName reports whether name is exactly the kind of directory name
// newSnapshotRoot writes: the stamp, a hyphen, and the digits MkdirTemp appends.
//
// Nothing else in the backup directory is a snapshot. The rule lives here alone,
// so a directory that is not a snapshot is never presented as one by
// `got restore`, and never a candidate for the removal `got prune` performs.
func isSnapshotName(name string) bool {
	// The layout is made of digits and separators only, so formatting any moment
	// with it yields exactly this many bytes.
	stamp := len(snapshotStampLayout)

	// The suffix is the random part MkdirTemp appends, which is never empty.
	if len(name) < stamp+1+1 || name[stamp] != '-' {
		return false
	}

	// The stamp is parsed rather than pattern matched, so a name carrying a month
	// or a day that does not exist is not mistaken for one got wrote.
	if _, err := time.Parse(snapshotStampLayout, name[:stamp]); err != nil {
		return false
	}

	for _, digit := range name[stamp+1:] {
		if digit < '0' || digit > '9' {
			return false
		}
	}

	return true
}

// newSnapshotRoot creates an empty snapshot directory under backupRoot and
// returns it.
func newSnapshotRoot() (string, error) {
	appDir, err := storeDir()
	if err != nil {
		return "", err
	}

	root := backupRoot(appDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("can't create the backup directory `%s`: %w", root, err)
	}

	// The snapshots live inside the repository, so the repository is told to
	// ignore them. A store that cannot be told is still backed up.
	if err := excludeStateDir(appDir); err != nil {
		fmt.Printf("warning: can't add `%s` to the repository's exclude file: %v\n", stateDirName, err)
	}

	// The timestamp is for a human reading the directory, so a collision (two
	// runs in the same second) is settled by the suffix MkdirTemp adds.
	dir, err := os.MkdirTemp(root, time.Now().Format(snapshotStampLayout)+"-")
	if err != nil {
		return "", fmt.Errorf("can't start a backup in `%s`: %w", root, err)
	}

	return dir, nil
}

// backUpTo copies the content the destination holds right now into dir, at the
// destination's mirrored path.
//
// The path that is read is the one the write will replace, not the home path: a
// destination reached through a symbolic link keeps the link, so the bytes that
// change, and therefore the bytes a restore needs, belong to the link target.
//
// The name the snapshot is written under is the destination's, not the store
// entry's, because a snapshot mirrors the home directory: restore maps every name
// in it through the home side. A template stores its destination under
// `destinationRel`, so `.bashrc.tmpl` is kept as `.bashrc` and a restore puts the
// previous bytes back where they came from.
func (e Entry) backUpTo(dir string) error {
	source, err := e.destination()
	if err != nil {
		return err
	}

	info, err := os.Stat(source)
	if err != nil {
		return fmt.Errorf("can't back up `%s`: %w", e.HomePath, err)
	}

	// Only a regular file has content worth keeping. An irregular destination
	// cannot be read without side effects, and the plan replaces it anyway.
	if !info.Mode().IsRegular() {
		return nil
	}

	content, err := os.ReadFile(source)
	if err != nil {
		// A destination the plan can overwrite without reading it (a write-only
		// file) is still updatable; refusing the whole run over a backup it never
		// promised in the first place would be worse than saying so.
		if errors.Is(err, iofs.ErrPermission) {
			fmt.Printf("warning: can't back up `%s` before overwriting it: %v\n", e.HomePath, err)
			return nil
		}

		return fmt.Errorf("can't back up `%s`: %w", e.HomePath, err)
	}

	target := filepath.Join(dir, destinationRel(e.Rel))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("can't back up `%s`: %w", e.HomePath, err)
	}

	if err := os.WriteFile(target, content, info.Mode().Perm()); err != nil {
		return fmt.Errorf("can't back up `%s`: %w", e.HomePath, err)
	}

	// os.WriteFile applies its mode only when it creates the file, so the mode is
	// set again: a restore has to give the file back as it was.
	if err := os.Chmod(target, info.Mode().Perm()); err != nil {
		return fmt.Errorf("can't back up `%s`: %w", e.HomePath, err)
	}

	return nil
}
