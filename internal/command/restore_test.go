package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// snapshotDirs returns every snapshot under the application directory, oldest
// name first, which is the order the names' timestamps already have.
func snapshotDirs(t *testing.T, appDir string) []string {
	t.Helper()

	root := filepath.Join(appDir, ".got", "backups")
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("reading the backup directory %q: %v", root, err)
	}

	dirs := make([]string, 0, len(entries))
	for _, entry := range entries {
		dirs = append(dirs, entry.Name())
	}

	return dirs
}

// latestSnapshot is the only snapshot that exists, which is the shape of every
// test that takes one and asks for it back by name. A test that takes a second
// snapshot has to use newSnapshotAfter: a name carries a timestamp and a random
// suffix, so the order snapshots are listed in is not the order they were taken.
func latestSnapshot(t *testing.T, appDir string) string {
	t.Helper()

	dirs := snapshotDirs(t, appDir)
	if len(dirs) != 1 {
		t.Fatalf("snapshots = %v, want exactly one", dirs)
	}

	return dirs[0]
}

// newSnapshotAfter is the snapshot that appeared after before was listed. Which
// one a run took cannot be read from the names: two runs in the same second
// differ only in the random suffix MkdirTemp appends, and "-1270963374" sorts
// before "-3639671930" whatever the order they were created in.
func newSnapshotAfter(t *testing.T, appDir string, before []string) string {
	t.Helper()

	known := make(map[string]bool, len(before))
	for _, name := range before {
		known[name] = true
	}

	var fresh []string
	for _, name := range snapshotDirs(t, appDir) {
		if !known[name] {
			fresh = append(fresh, name)
		}
	}
	if len(fresh) != 1 {
		t.Fatalf("snapshots added by the run = %v, want exactly one", fresh)
	}

	return fresh[0]
}

// Guards the whole point of the backup: a file the user wants back after an
// apply can be brought back, and the state it replaced is not lost either.
func TestRestoreBringsBackWhatApplyOverwrote(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	// The user keeps working after the apply, and wants the previous version
	// back afterwards.
	writeHomeFile(t, home, ".bashrc", "export EDITOR=ed\n")

	before := snapshotDirs(t, appDir)
	name := latestSnapshot(t, appDir)
	if err := (&RestoreCommand{snapshot: name}).Execute(); err != nil {
		t.Fatalf("RestoreCommand.Execute() returned error: %v", err)
	}
	taken := newSnapshotAfter(t, appDir, before)

	got, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading the restored file: %v", err)
	}
	if want := "export EDITOR=vi\n"; string(got) != want {
		t.Errorf("restored content = %q, want %q", string(got), want)
	}

	// Restoring is itself a write, so the state it replaced is recoverable.
	saved := filepath.Join(appDir, ".got", "backups", taken, ".bashrc")
	content, err := os.ReadFile(saved)
	if err != nil {
		t.Fatalf("reading the snapshot the restore took: %v", err)
	}
	if want := "export EDITOR=ed\n"; string(content) != want {
		t.Errorf("snapshot taken by the restore = %q, want the content it replaced %q", string(content), want)
	}
}

// Without arguments the command has to say which snapshots exist, or the name it
// expects cannot be discovered.
func TestRestoreListsSnapshotsWithoutArguments(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".vimrc", "set number\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")
	writeHomeFile(t, home, ".vimrc", "set nonumber\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	out := captureStdout(t, func() {
		if err := (&RestoreCommand{}).Execute(); err != nil {
			t.Errorf("RestoreCommand.Execute() with no arguments returned error: %v", err)
		}
	})

	for _, want := range []string{latestSnapshot(t, appDir), "2 file(s)"} {
		if !strings.Contains(out, want) {
			t.Errorf("restore listing = %q, want it to contain %q", out, want)
		}
	}
}

// A single file is restored on its own, so a good config is not rolled back just
// because a neighbour has to be.
func TestRestoreRestoresOnlyTheNamedFile(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".vimrc", "set number\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")
	writeHomeFile(t, home, ".vimrc", "set nonumber\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	name := latestSnapshot(t, appDir)
	if err := (&RestoreCommand{snapshot: name, path: ".bashrc"}).Execute(); err != nil {
		t.Fatalf("RestoreCommand.Execute() returned error: %v", err)
	}

	restored, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading the restored file: %v", err)
	}
	if want := "export EDITOR=vi\n"; string(restored) != want {
		t.Errorf("restored content = %q, want %q", string(restored), want)
	}

	untouched, err := os.ReadFile(filepath.Join(home, ".vimrc"))
	if err != nil {
		t.Fatalf("reading the file that was not named: %v", err)
	}
	if want := "set number\n"; string(untouched) != want {
		t.Errorf("file that was not named = %q, want it left at %q", string(untouched), want)
	}
}

// The backup is the only record of the mode the file had, so a restore gives it
// back instead of keeping whatever the current file was set to.
func TestRestoreAppliesTheBackedUpMode(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".secret-conf", "token = new\n")

	writeHomeFile(t, home, ".secret-conf", "token = old\n")
	destination := filepath.Join(home, ".secret-conf")
	if err := os.Chmod(destination, 0o600); err != nil {
		t.Fatalf("making the destination private: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}
	if err := os.Chmod(destination, 0o644); err != nil {
		t.Fatalf("widening the destination mode: %v", err)
	}

	if err := (&RestoreCommand{snapshot: latestSnapshot(t, appDir)}).Execute(); err != nil {
		t.Fatalf("RestoreCommand.Execute() returned error: %v", err)
	}

	info, err := os.Stat(destination)
	if err != nil {
		t.Fatalf("stating the restored file: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("restored mode = %v, want the backed up mode %v", got, want)
	}
}

func TestRestoreRefusesAnUnknownSnapshot(t *testing.T) {
	_, appDir := sandbox(t)

	cmd := RestoreCommand{snapshot: "does-not-exist"}
	err := cmd.Execute()
	if err == nil {
		t.Fatal("RestoreCommand.Execute(unknown snapshot) returned no error")
	}
	if !strings.Contains(err.Error(), "does-not-exist") {
		t.Errorf("error = %q, want it to name the unknown snapshot", err)
	}

	if dirs := snapshotDirs(t, appDir); len(dirs) != 0 {
		t.Errorf("snapshots = %v, want none after a refused restore", dirs)
	}
}

// The name comes from the command line, so it must not be able to point outside
// the backup directory.
func TestRestoreRefusesASnapshotNameThatEscapesTheBackupDirectory(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	for _, name := range []string{"..", "../..", "/", ".bashrc"} {
		cmd := RestoreCommand{snapshot: name}
		if err := cmd.Execute(); err == nil {
			t.Errorf("RestoreCommand.Execute(%q) returned no error", name)
		}
	}
}

func TestRestoreRefusesAFileTheSnapshotDoesNotHold(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	cmd := RestoreCommand{snapshot: latestSnapshot(t, appDir), path: ".vimrc"}
	err := cmd.Execute()
	if err == nil {
		t.Fatal("RestoreCommand.Execute(file absent from the snapshot) returned no error")
	}
	if !strings.Contains(err.Error(), ".vimrc") {
		t.Errorf("error = %q, want it to name the file it could not restore", err)
	}
}

// The snapshot a restore takes before writing is the safety net for the restore
// itself, so a snapshot that cannot be started stops it before the first write.
func TestRestoreWritesNothingWhenItsSnapshotFails(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("permission bits are ignored here, so the snapshot cannot be made to fail")
	}

	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	writeHomeFile(t, home, ".bashrc", "export EDITOR=ed\n")

	root := filepath.Join(appDir, ".got", "backups")
	if err := os.Chmod(root, 0o500); err != nil {
		t.Fatalf("making the backup directory read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	cmd := RestoreCommand{snapshot: latestSnapshot(t, appDir)}
	if err := cmd.Execute(); err == nil {
		t.Fatal("RestoreCommand.Execute() with an unusable backup directory returned no error")
	}

	got, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading the untouched file: %v", err)
	}
	if want := "export EDITOR=ed\n"; string(got) != want {
		t.Errorf("file content = %q, want it left at %q", string(got), want)
	}
}

// Covers the suffix rule across a backup: a snapshot mirrors the home directory,
// so the previous content of a rendered destination has to come back at the
// destination, not at the store entry's name. A snapshot written under the store
// name would make restore create `~/.bashrc.tmpl` and leave `~/.bashrc` alone.
func TestRestoreBringsBackWhatATemplateOverwrote(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")

	destination := filepath.Join(home, ".bashrc")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")
	if err := os.Chmod(destination, 0o600); err != nil {
		t.Fatalf("making the destination private: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	applied, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("reading the applied destination: %v", err)
	}
	if want := "export EDITOR=nvim\n"; string(applied) != want {
		t.Fatalf("applied destination = %q, want the rendered content %q", string(applied), want)
	}

	if err := os.Chmod(destination, 0o644); err != nil {
		t.Fatalf("widening the destination mode: %v", err)
	}

	before := snapshotDirs(t, appDir)
	name := latestSnapshot(t, appDir)
	if err := (&RestoreCommand{snapshot: name}).Execute(); err != nil {
		t.Fatalf("RestoreCommand.Execute() returned error: %v", err)
	}

	restored, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("reading the restored destination: %v", err)
	}
	if want := "export EDITOR=vi\n"; string(restored) != want {
		t.Errorf("restored content = %q, want the previous content %q", string(restored), want)
	}

	if _, err := os.Lstat(filepath.Join(home, ".bashrc.tmpl")); !os.IsNotExist(err) {
		t.Error("restore created the store entry's name in the home directory instead of restoring the destination")
	}

	info, err := os.Stat(destination)
	if err != nil {
		t.Fatalf("stating the restored destination: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("restored mode = %v, want the backed up mode %v", got, want)
	}

	// The restore is itself an overwrite, so its snapshot mirrors the home
	// directory too: the content it replaced is kept under the destination name.
	taken := newSnapshotAfter(t, appDir, before)
	saved, err := os.ReadFile(filepath.Join(appDir, ".got", "backups", taken, ".bashrc"))
	if err != nil {
		t.Fatalf("reading the snapshot the restore took: %v", err)
	}
	if want := "export EDITOR=nvim\n"; string(saved) != want {
		t.Errorf("snapshot taken by the restore = %q, want the content it replaced %q", string(saved), want)
	}
	if _, err := os.Lstat(filepath.Join(appDir, ".got", "backups", taken, ".bashrc.tmpl")); !os.IsNotExist(err) {
		t.Error("the snapshot the restore took kept the store entry's name instead of the destination")
	}
}
