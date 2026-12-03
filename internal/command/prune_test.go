package command

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// storeRoot is the sandbox's store, resolved the way a command resolves it.
func storeRoot(t *testing.T) string {
	t.Helper()

	appDir, err := storeDir()
	if err != nil {
		t.Fatalf("resolving the store: %v", err)
	}

	return appDir
}

// snapshotName is a name in the format newSnapshotRoot writes, spelled out here
// rather than derived from the tool: the stamp down to the second, a hyphen, and
// the digits MkdirTemp appends. Pinning it in the test is what makes the
// recognition rule testable at all.
func snapshotName(second int) string {
	return fmt.Sprintf("20261201-1058%02d-283989857", second)
}

// seedSnapshot takes a snapshot through newSnapshotRoot, the code path apply and
// restore use, holding one file. A test that needs to know which snapshot is the
// newest has to name it itself: a real name carries the second it was taken and a
// random suffix, so two snapshots taken in the same second cannot be ordered.
// seedAge orders the snapshots a test seeds: each one is dated a second after the
// previous one, because a run of them shares its stamp down to the second and the
// modification time is what tells them apart.
var seedAge = time.Date(2026, 12, 1, 10, 58, 0, 0, time.UTC)

func seedSnapshot(t *testing.T) string {
	t.Helper()

	dir, err := newSnapshotRoot()
	if err != nil {
		t.Fatalf("taking a snapshot: %v", err)
	}

	writeHomeFile(t, dir, ".bashrc", "export EDITOR=vi\n")

	if err := os.Chtimes(dir, seedAge, seedAge); err != nil {
		t.Fatalf("dating the snapshot: %v", err)
	}
	seedAge = seedAge.Add(time.Second)

	return filepath.Base(dir)
}

// seedNamedSnapshot writes a snapshot directory under an explicit name, holding
// the given number of files so the count in the output is checkable.
func seedNamedSnapshot(t *testing.T, name string, files int) {
	t.Helper()

	dir := filepath.Join(backupRoot(storeRoot(t)), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating the snapshot %q: %v", name, err)
	}

	for i := range files {
		writeHomeFile(t, dir, fmt.Sprintf("file%d", i), "content\n")
	}
}

// assertListing compares everything the backup directory holds now with the names
// the run was supposed to leave: a name that is gone is a name the run removed,
// whoever it belonged to.
func assertListing(t *testing.T, appDir string, want ...string) {
	t.Helper()

	left := append([]string{}, want...)
	sort.Strings(left)

	got := snapshotDirs(t, appDir)
	if strings.Join(got, "\n") != strings.Join(left, "\n") {
		t.Errorf("backup directory holds %v, want %v", got, left)
	}
}

// The retention policy is count based and the default is ten, so a store that
// accumulated more is trimmed down to the newest ten and no further.
func TestPruneKeepsTheNewestTenByDefault(t *testing.T) {
	_, appDir := sandbox(t)

	// Seeded oldest first, so the slice is already in age order.
	names := make([]string, 0, 12)
	for range 12 {
		names = append(names, seedSnapshot(t))
	}
	gone, kept := names[:2], names[2:]

	out := captureStdout(t, func() {
		cmd := &PruneCommand{}
		cmd.Setup()
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() with the default --keep returned error: %v", err)
		}
	})

	want := strings.Join([]string{
		"removed " + gone[0] + " (1 file(s))",
		"removed " + gone[1] + " (1 file(s))",
		"removed 2 snapshot(s), 10 kept",
		"",
	}, "\n")
	if out != want {
		t.Errorf("prune output = %q, want exactly %q", out, want)
	}

	assertListing(t, appDir, kept...)
}

// The newest snapshot is the one a restore reaches for, so no --keep can take it:
// a count of one keeps it, and a count below one is still it.
func TestPruneAlwaysKeepsTheNewestSnapshot(t *testing.T) {
	for _, keep := range []int{1, 0} {
		t.Run(fmt.Sprintf("--keep %d", keep), func(t *testing.T) {
			_, appDir := sandbox(t)

			oldest, middle, newest := snapshotName(1), snapshotName(2), snapshotName(3)
			seedNamedSnapshot(t, oldest, 1)
			seedNamedSnapshot(t, middle, 2)
			seedNamedSnapshot(t, newest, 3)

			out := captureStdout(t, func() {
				cmd := &PruneCommand{keep: keep}
				if err := cmd.Execute(); err != nil {
					t.Errorf("Execute() returned error: %v", err)
				}
			})

			want := strings.Join([]string{
				"removed " + oldest + " (1 file(s))",
				"removed " + middle + " (2 file(s))",
				"removed 2 snapshot(s), 1 kept",
				"",
			}, "\n")
			if out != want {
				t.Errorf("prune output = %q, want exactly %q", out, want)
			}

			assertListing(t, appDir, newest)
		})
	}
}

// --dry-run reports the same plan and removes nothing, so the answer to "what
// would this delete" is safe to ask.
func TestPruneDryRunRemovesNothing(t *testing.T) {
	_, appDir := sandbox(t)

	names := make([]string, 0, 12)
	for range 12 {
		names = append(names, seedSnapshot(t))
	}
	gone := names[:2]

	out := captureStdout(t, func() {
		cmd := &PruneCommand{keep: defaultKeep, dryRun: true}
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() with --dry-run returned error: %v", err)
		}
	})

	want := strings.Join([]string{
		"would remove " + gone[0] + " (1 file(s))",
		"would remove " + gone[1] + " (1 file(s))",
		"would remove 2 snapshot(s), 10 kept",
		"",
	}, "\n")
	if out != want {
		t.Errorf("prune --dry-run output = %q, want exactly %q", out, want)
	}

	assertListing(t, appDir, names...)
}

// Only a directory named the way got names a snapshot is a candidate. Everything
// else in the backup directory is somebody else's, so it is reported and left
// alone, and it does not count towards --keep either.
func TestPruneLeavesWhatIsNotASnapshotAlone(t *testing.T) {
	_, appDir := sandbox(t)
	root := backupRoot(storeRoot(t))

	oldest, middle, newest := snapshotName(1), snapshotName(2), snapshotName(3)
	seedNamedSnapshot(t, oldest, 1)
	seedNamedSnapshot(t, middle, 2)
	seedNamedSnapshot(t, newest, 3)

	foreign := filepath.Join(root, "dotfiles-backup")
	writeHomeFile(t, foreign, "kept.txt", "not a snapshot\n")
	writeHomeFile(t, root, "notes.txt", "not a snapshot either\n")

	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(root, "link-to-target")); err != nil {
		t.Fatalf("creating the symbolic link: %v", err)
	}

	out := captureStdout(t, func() {
		cmd := &PruneCommand{keep: 1}
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() returned error: %v", err)
		}
	})

	want := strings.Join([]string{
		"ignored dotfiles-backup (not a snapshot)",
		"ignored link-to-target (not a snapshot)",
		"ignored notes.txt (not a snapshot)",
		"removed " + oldest + " (1 file(s))",
		"removed " + middle + " (2 file(s))",
		"removed 2 snapshot(s), 1 kept",
		"",
	}, "\n")
	if out != want {
		t.Errorf("prune output = %q, want exactly %q", out, want)
	}

	assertListing(t, appDir, newest, "dotfiles-backup", "link-to-target", "notes.txt")

	if _, err := os.Stat(filepath.Join(foreign, "kept.txt")); err != nil {
		t.Errorf("the foreign directory lost its content: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "notes.txt")); err != nil {
		t.Errorf("the foreign file is gone: %v", err)
	}
	info, err := os.Lstat(filepath.Join(root, "link-to-target"))
	if err != nil {
		t.Fatalf("stating the symbolic link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("`link-to-target` mode = %v, want it left as a symbolic link", info.Mode())
	}
}

// A snapshot is never reached through a symbolic link: the link is reported like
// any other foreign entry, the directory it points at keeps everything, and the
// link itself is not removed even when the run has to make room.
func TestPruneDoesNotFollowASymlinkedSnapshot(t *testing.T) {
	_, appDir := sandbox(t)

	kept := seedSnapshot(t)

	linked := snapshotName(4)
	target := t.TempDir()
	writeHomeFile(t, target, ".bashrc", "export EDITOR=vi\n")
	if err := os.Symlink(target, filepath.Join(backupRoot(storeRoot(t)), linked)); err != nil {
		t.Fatalf("creating the symbolic link: %v", err)
	}

	out := captureStdout(t, func() {
		cmd := &PruneCommand{keep: 1}
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() returned error: %v", err)
		}
	})

	want := strings.Join([]string{
		"ignored " + linked + " (not a snapshot)",
		"nothing to prune: 1 snapshot(s), all kept",
		"",
	}, "\n")
	if out != want {
		t.Errorf("prune output = %q, want exactly %q", out, want)
	}

	if _, err := os.Lstat(filepath.Join(backupRoot(storeRoot(t)), linked)); err != nil {
		t.Errorf("the symbolic link is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, ".bashrc")); err != nil {
		t.Errorf("the directory the link points at lost its content: %v", err)
	}

	assertListing(t, appDir, linked, kept)
}

// A name that is not exactly the stamp and its digits is not a snapshot, so a
// near miss is neither removed nor counted among the ones --keep preserves.
func TestPruneIgnoresMalformedSnapshotNames(t *testing.T) {
	_, appDir := sandbox(t)

	oldest, newest := snapshotName(5), snapshotName(6)
	seedNamedSnapshot(t, oldest, 1)
	seedNamedSnapshot(t, newest, 1)

	malformed := []string{
		"20261201-105800",       // the stamp without the suffix MkdirTemp appends
		"20261201-105800-",      // an empty suffix
		"20261201-105800-abc",   // a suffix that is not made of digits
		"20261301-105800-123",   // a month that does not exist
		"2026120-105800-123",    // a stamp that is too short
		"20261201-105800-123-4", // one field too many
		"notes",                 // an unrelated directory
	}
	for _, name := range malformed {
		seedNamedSnapshot(t, name, 1)
	}

	// The name is right but it is a file, so there is nothing to remove.
	shaped := "20261201-105807-123"
	writeHomeFile(t, backupRoot(storeRoot(t)), shaped, "not a snapshot\n")

	out := captureStdout(t, func() {
		cmd := &PruneCommand{keep: 1}
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() returned error: %v", err)
		}
	})

	// The backup directory is read in name order, so the ignored lines come out
	// sorted however the test seeded them.
	junk := append([]string{shaped}, malformed...)
	sort.Strings(junk)

	lines := make([]string, 0, len(junk)+3)
	for _, name := range junk {
		lines = append(lines, "ignored "+name+" (not a snapshot)")
	}
	lines = append(lines,
		"removed "+oldest+" (1 file(s))",
		"removed 1 snapshot(s), 1 kept",
		"",
	)
	want := strings.Join(lines, "\n")
	if out != want {
		t.Errorf("prune output = %q, want exactly %q", out, want)
	}

	assertListing(t, appDir, append([]string{newest, shaped}, malformed...)...)
	for _, name := range malformed {
		if _, err := os.Stat(filepath.Join(backupRoot(storeRoot(t)), name)); err != nil {
			t.Errorf("the directory `%s` is gone: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(backupRoot(storeRoot(t)), shaped)); err != nil {
		t.Errorf("the file `%s` is gone: %v", shaped, err)
	}
}

// With nothing to prune the command still answers, on one line, and succeeds: an
// empty answer is not a failure.
func TestPruneWithNothingToPruneSaysSoInOneLine(t *testing.T) {
	_, appDir := sandbox(t)

	names := []string{snapshotName(1), snapshotName(2), snapshotName(3)}
	for _, name := range names {
		seedNamedSnapshot(t, name, 1)
	}

	out := captureStdout(t, func() {
		cmd := &PruneCommand{}
		cmd.Setup()
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() with nothing to prune returned error: %v", err)
		}
	})

	if want := "nothing to prune: 3 snapshot(s), all kept\n"; out != want {
		t.Errorf("prune output = %q, want exactly %q", out, want)
	}

	assertListing(t, appDir, names...)
}

// A store that never took a backup has no backup directory at all, and that is
// not an error either.
func TestPruneWithNoSnapshotsSucceeds(t *testing.T) {
	_, appDir := sandbox(t)

	out := captureStdout(t, func() {
		cmd := &PruneCommand{}
		cmd.Setup()
		if err := cmd.Execute(); err != nil {
			t.Errorf("Execute() without a backup directory returned error: %v", err)
		}
	})

	if want := "nothing to prune: no snapshots yet\n"; out != want {
		t.Errorf("prune output = %q, want exactly %q", out, want)
	}

	if _, err := os.Stat(filepath.Join(appDir, stateDirName, snapshotDirName)); !os.IsNotExist(err) {
		t.Error("prune created the backup directory")
	}
}

// A backup directory that cannot be read fails the run instead of answering
// "nothing to prune": the contract is one line on stderr and exit 1, with the
// snapshots as they were.
func TestPruneFailsWhenTheBackupDirectoryCannotBeRead(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("permission bits are ignored here, so the backup directory cannot be made unreadable")
	}

	_, appDir := sandbox(t)

	oldest, newest := snapshotName(1), snapshotName(2)
	seedNamedSnapshot(t, oldest, 1)
	seedNamedSnapshot(t, newest, 1)

	root := filepath.Join(appDir, stateDirName, snapshotDirName)
	if err := os.Chmod(root, 0o000); err != nil {
		t.Fatalf("making the backup directory unreadable: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	out := captureStdout(t, func() {
		cmd := &PruneCommand{keep: 1}
		if err := cmd.Execute(); err == nil {
			t.Error("Execute() with an unreadable backup directory returned no error")
		}
	})

	if out != "" {
		t.Errorf("prune output = %q, want silence on a failure", out)
	}

	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatalf("restoring the backup directory mode: %v", err)
	}

	assertListing(t, appDir, oldest, newest)
}

// Pruning is a command and only a command: apply keeps taking snapshots exactly
// as it does today, and never removes one.
func TestApplyDoesNotPruneSnapshots(t *testing.T) {
	home, appDir := sandbox(t)

	names := make([]string, 0, 12)
	for second := 1; second <= 12; second++ {
		name := snapshotName(second)
		seedNamedSnapshot(t, name, 1)
		names = append(names, name)
	}

	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	captureStdout(t, func() {
		if err := (&ApplyCommand{}).Execute(); err != nil {
			t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
		}
	})

	left := snapshotDirs(t, appDir)
	if len(left) != len(names)+1 {
		t.Errorf("snapshots after apply = %v, want the 12 seeded ones and the one apply took", left)
	}
	for _, name := range names {
		if _, err := os.Stat(filepath.Join(backupRoot(storeRoot(t)), name)); err != nil {
			t.Errorf("apply removed the snapshot `%s`: %v", name, err)
		}
	}
}

// restore's listing and prune read the same rule: a directory that is not a
// snapshot is never presented as one, or it would be offered for a restore it
// cannot serve.
// The listing behaved this way before pruning existed and still does: every
// directory in the backup root is shown, whatever its name. Pruning applies its own
// rule before deleting anything, so a foreign directory is visible to the user and
// neither listed nor removed as a snapshot.
func TestRestoreListsEveryDirectoryAsBefore(t *testing.T) {
	_, _ = sandbox(t)
	root := backupRoot(storeRoot(t))

	first, second := snapshotName(1), snapshotName(2)
	seedNamedSnapshot(t, first, 1)
	seedNamedSnapshot(t, second, 2)

	writeHomeFile(t, filepath.Join(root, "dotfiles-backup"), "kept.txt", "not a snapshot\n")
	writeHomeFile(t, root, "notes.txt", "not a snapshot either\n")
	if err := os.Symlink(t.TempDir(), filepath.Join(root, snapshotName(9))); err != nil {
		t.Fatalf("creating the symbolic link: %v", err)
	}

	out := captureStdout(t, func() {
		if err := listSnapshots(os.Stdout); err != nil {
			t.Errorf("listSnapshots() returned error: %v", err)
		}
	})

	want := strings.Join([]string{
		first + "  1 file(s)",
		second + "  2 file(s)",
		"dotfiles-backup  1 file(s)",
		"",
	}, "\n")
	if out != want {
		t.Errorf("restore listing = %q, want exactly %q", out, want)
	}
}

// Two snapshots taken in the same second share their stamp and differ only by the
// random suffix MkdirTemp appends, so the name does not say which is newer. The
// newest one still has to survive: it is the restore point a user reaches for.
func TestPruneKeepsTheNewerSnapshotWhenTwoShareASecond(t *testing.T) {
	_, _ = sandbox(t)
	root := backupRoot(storeRoot(t))

	stamp := snapshotName(0)[:len("20060102-150405")]
	older := stamp + "-9999999999"
	newer := stamp + "-1111111111"

	seedNamedSnapshot(t, older, 1)
	seedNamedSnapshot(t, newer, 1)

	// The suffix makes the older snapshot sort last by name; its modification time
	// says what really happened.
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root, older), past, past); err != nil {
		t.Fatalf("dating the older snapshot: %v", err)
	}

	if err := pruneSnapshots(io.Discard, root, 1, false); err != nil {
		t.Fatalf("pruneSnapshots() returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(root, newer)); err != nil {
		t.Errorf("the newer snapshot is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, older)); !os.IsNotExist(err) {
		t.Errorf("the older snapshot survived, want it pruned")
	}
}
