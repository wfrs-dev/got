package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// snapshotExcludeRule is what got is expected to write: only the snapshot
// directory is kept out of git, so `.got/template-data.yaml` stays visible and
// the user can commit it with the rest of the store.
const snapshotExcludeRule = ".got/backups/"

// legacyStateExcludeRule is what earlier versions wrote. A store upgrading from
// one of them still holds it, and it has to be replaced instead of joined.
const legacyStateExcludeRule = ".got/"

// excludeFile returns the repository's local exclude file, creating the `.git`
// directory that holds it the way `git init` would.
func excludeFile(t *testing.T, appDir string) string {
	t.Helper()

	path := filepath.Join(appDir, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("creating the git info directory: %v", err)
	}

	return path
}

// readExclude returns the exclude file's content, or an empty string when apply
// did not create it.
func readExclude(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatalf("reading the exclude file: %v", err)
	}

	return string(content)
}

// countExcludeLine is how many lines of the exclude file are the given rule,
// ignoring comments and surrounding spaces.
func countExcludeLine(t *testing.T, content, rule string) int {
	t.Helper()

	count := 0
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == rule || line == strings.TrimSuffix(rule, "/") {
			count++
		}
	}

	return count
}

// The backup snapshots live inside the repository, so a repository that tracks
// its own dotfiles would show them as untracked and let them be committed by
// accident. Only the snapshot directory is excluded: `.got/template-data.yaml`
// is a file the user keeps and versions by hand, so hiding the whole `.got`
// would refuse it to `git add`.
func TestApplyExcludesOnlyTheSnapshotsFromGit(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if got, want := readExclude(t, exclude), snapshotExcludeRule+"\n"; got != want {
		t.Errorf("exclude file = %q, want exactly %q", got, want)
	}
}

// The rule got writes has to be recognisable on a later run, so it is not
// appended a second time.
func TestApplyDoesNotRepeatTheExclusion(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)
	if err := os.WriteFile(exclude, []byte(snapshotExcludeRule+"\n"), 0o644); err != nil {
		t.Fatalf("seeding the exclude file: %v", err)
	}
	seeded, err := os.Stat(exclude)
	if err != nil {
		t.Fatalf("stating the exclude file: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	// The second run overwrites again, so it takes a snapshot and asks for the
	// exclusion again.
	writeHomeFile(t, home, ".bashrc", "export EDITOR=emacs\n")
	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("second ApplyCommand.Execute() returned error: %v", err)
	}

	if got, want := readExclude(t, exclude), snapshotExcludeRule+"\n"; got != want {
		t.Errorf("exclude file = %q, want exactly %q from two runs", got, want)
	}

	// The file belongs to the user, so a store that already carries the rule is
	// left alone instead of being rewritten with the same bytes.
	after, err := os.Stat(exclude)
	if err != nil {
		t.Fatalf("stating the exclude file: %v", err)
	}
	if !after.ModTime().Equal(seeded.ModTime()) {
		t.Errorf("exclude file mtime = %v, want it left at %v", after.ModTime(), seeded.ModTime())
	}
}

// A store whose exclude file still ignores the whole state directory is
// narrowed, not joined: keeping the old rule would leave the data file hidden
// and give the store two rules that disagree.
func TestApplyReplacesTheOldStateDirectoryRule(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)
	seeded := "# mine\n" + legacyStateExcludeRule + "\n*.swp\n"
	if err := os.WriteFile(exclude, []byte(seeded), 0o644); err != nil {
		t.Fatalf("seeding the exclude file: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got := readExclude(t, exclude)
	want := "# mine\n" + snapshotExcludeRule + "\n*.swp\n"
	if got != want {
		t.Errorf("exclude file = %q, want exactly %q", got, want)
	}

	if n := countExcludeLine(t, got, legacyStateExcludeRule); n != 0 {
		t.Errorf("exclude file = %q, want no %q rule left behind", got, legacyStateExcludeRule)
	}
}

// The exclude file is shared with the user's own rules, so a rule that is
// appended has to leave them alone and land on a line of its own.
func TestApplyAppendsTheExclusionWithoutBreakingExistingRules(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	exclude := excludeFile(t, appDir)
	if err := os.WriteFile(exclude, []byte("# mine\n*.swp"), 0o644); err != nil {
		t.Fatalf("seeding the exclude file: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	content := readExclude(t, exclude)
	for _, want := range []string{"# mine", "*.swp", snapshotExcludeRule} {
		if !strings.Contains(content, want) {
			t.Errorf("exclude file = %q, want it to keep %q", content, want)
		}
	}

	// The seeded file had no trailing newline, so a plain append would have
	// produced "*.swp.got/backups/".
	if strings.Contains(content, "*.swp"+snapshotExcludeRule) {
		t.Errorf("exclude file = %q, want the rule on its own line", content)
	}
}

// A store that is not a git repository has no exclude file to write, and the
// backup still has to be taken.
func TestApplyBacksUpWithoutAGitRepository(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	snapshotDir(t, appDir)

	if _, err := os.Stat(filepath.Join(appDir, ".git")); !os.IsNotExist(err) {
		t.Error("apply created a .git directory in a store that is not a repository")
	}
}

// The data file is meant to be committed with the store. After the first
// snapshot the snapshots are still invisible to git, but the data file is a
// normal file of the repository.
func TestApplyLeavesTheTemplateDataFileCommittable(t *testing.T) {
	requireGit(t)

	home, appDir := sandbox(t)
	isolateGitConfig(t)

	dataFile := filepath.Join(stateDirName, templateDataFile)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, dataFile, "theme: dark\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	gitIn(t, appDir, "init", "--quiet")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	// The snapshots stay out of the repository's status.
	snapshot := snapshotDir(t, appDir)
	gitIn(t, appDir, "check-ignore", "--quiet", snapshot)

	// The data file does not, so `git add` accepts it like any other file.
	checkIgnore := exec.Command("git", "-C", appDir, "check-ignore", "--quiet", dataFile)
	err := checkIgnore.Run()
	if err == nil {
		t.Errorf("`git check-ignore %s` says the data file is ignored", dataFile)
	} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
		t.Errorf("`git check-ignore %s` = %v, want exit code 1 (not ignored)", dataFile, err)
	}

	gitIn(t, appDir, "add", dataFile)
}

// The narrow rule has two spellings git accepts for a directory, and so does the
// wide one a store upgrading from an older version still holds. Both functions
// that read an exclude file share one predicate, so every spelling is recognised
// by both: hasExcludeRule sees it, and replaceExcludeRule collapses it into the
// one rule got writes.
func TestExcludeRulesShareEverySpelling(t *testing.T) {
	for _, tc := range []struct {
		name string
		line string
	}{
		{name: stateDirName, line: stateDirName},
		{name: stateDirName, line: stateDirName + "/"},
		{name: snapshotRule, line: snapshotRule},
		{name: snapshotRule, line: excludeRule},
	} {
		t.Run(tc.line, func(t *testing.T) {
			content := "# mine\n  " + tc.line + "  \n*.swp\n"

			if !hasExcludeRule(content, tc.name) {
				t.Errorf("hasExcludeRule(%q, %q) = false, want true", content, tc.name)
			}

			path := filepath.Join(t.TempDir(), "exclude")
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatalf("seeding the exclude file: %v", err)
			}
			if err := replaceExcludeRule(path, content); err != nil {
				t.Fatalf("replaceExcludeRule() returned error: %v", err)
			}

			got := readExclude(t, path)
			want := "# mine\n" + excludeRule + "\n*.swp\n"
			if got != want {
				t.Errorf("exclude file = %q, want exactly %q", got, want)
			}
		})
	}
}
