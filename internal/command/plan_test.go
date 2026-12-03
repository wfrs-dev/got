package command

import (
	"errors"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Covers S1: the name decides, not the bytes. A store entry ending in `.tmpl`
// is rendered and deployed without the suffix, wherever in the tree it lives.
func TestApplyRendersSuffixedTemplatesAndDropsTheSuffix(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".config/foo/bar.conf.tmpl", "theme = dark\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	for _, tc := range []struct {
		store string
		dest  string
		want  string
	}{
		{store: ".bashrc.tmpl", dest: ".bashrc", want: "export EDITOR=nvim\n"},
		{store: ".config/foo/bar.conf.tmpl", dest: ".config/foo/bar.conf", want: "theme = dark\n"},
	} {
		got, err := os.ReadFile(filepath.Join(home, tc.dest))
		if err != nil {
			t.Fatalf("reading the destination of %q: %v", tc.store, err)
		}
		if string(got) != tc.want {
			t.Errorf("destination of %q = %q, want %q", tc.store, string(got), tc.want)
		}

		if _, err := os.Stat(filepath.Join(home, tc.store)); !os.IsNotExist(err) {
			t.Errorf("store entry %q was mirrored with its suffix instead of dropped", tc.store)
		}
	}
}

// Covers S2: content no longer decides. A UTF-8 file that is not named `.tmpl`
// reaches the home directory with its bytes untouched, `{{` included.
func TestApplyCopiesTextThatIsNotNamedTemplateLiterally(t *testing.T) {
	home, appDir := sandbox(t)
	content := "note: {{.ThisIsCopiedNotRendered}}\n"

	writeHomeFile(t, appDir, ".vimrc", content)

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".vimrc"))
	if err != nil {
		t.Fatalf("reading the copied file: %v", err)
	}
	if string(got) != content {
		t.Errorf("copied content = %q, want it copied byte for byte as %q", string(got), content)
	}
}

// Covers the other half of S2: a `.tmpl` file is rendered whatever its bytes
// look like, so bytes that used to be sniffed as binary still go through the
// template engine. The dry run is what shows which kind the plan chose.
func TestApplyRendersASuffixedFileWhateverItsBytesLookLike(t *testing.T) {
	home, appDir := sandbox(t)
	content := "binary\x00payload"
	writeHomeFile(t, appDir, "bin/tool.tmpl", content)

	out := captureStdout(t, func() {
		if err := (&ApplyCommand{dryRun: true}).Execute(); err != nil {
			t.Errorf("ApplyCommand.Execute(dry-run) returned error: %v", err)
		}
	})

	if want := "[dry-run] would render " + filepath.Join(home, "bin", "tool"); !strings.Contains(out, want) {
		t.Errorf("dry run output = %q, want it to contain %q", out, want)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, "bin", "tool"))
	if err != nil {
		t.Fatalf("reading the rendered destination: %v", err)
	}
	if string(got) != content {
		t.Errorf("rendered content = %q, want %q", string(got), content)
	}
}

// Covers S6: a store entry and its template render to the same destination, so
// the run is refused before any write and the message names both store entries.
func TestApplyRefusesTwoEntriesThatWriteTheSameDestination(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=vi\n")
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(colliding destinations) = nil, want an error")
	}

	for _, want := range []string{"`.bashrc`", "`.bashrc.tmpl`"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %s", err, want)
		}
	}

	if _, err := os.Stat(filepath.Join(home, ".bashrc")); !os.IsNotExist(err) {
		t.Error("apply wrote a colliding destination instead of refusing the whole run")
	}
	assertNoBackupSnapshot(t, appDir)
}

// Covers S7: status and diff answer with the entries apply would write, so a
// suffixed store entry is reported at its destination while diff keeps naming
// the store entry the user edits.
func TestStatusAndDiffReportTheEntriesApplyWrites(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".vimrc.tmpl", "set number\n")
	writeHomeFile(t, appDir, "bin/tool", "binary\x00payload")

	statusOut := captureStdout(t, func() {
		if err := (&StatusCommand{}).Execute(); err != nil {
			t.Errorf("StatusCommand.Execute() returned error: %v", err)
		}
	})
	diffOut := captureStdout(t, func() {
		if err := (&DiffCommand{}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute() returned error: %v", err)
		}
	})

	destinations := []string{filepath.Join(home, ".vimrc"), filepath.Join(home, "bin", "tool")}
	for _, dest := range destinations {
		if !strings.Contains(statusOut, dest) {
			t.Errorf("status output = %q, want it to name %q", statusOut, dest)
		}
		if !strings.Contains(diffOut, dest) {
			t.Errorf("diff output = %q, want it to name %q", diffOut, dest)
		}
	}

	if want := "2 file(s): 2 to create, 0 to overwrite, 0 unchanged"; !strings.Contains(statusOut, want) {
		t.Errorf("status output = %q, want the summary %q", statusOut, want)
	}

	// diff names the store entry, which is the file the user edits.
	if want := "  <- .vimrc.tmpl"; !strings.Contains(diffOut, want) {
		t.Errorf("diff output = %q, want it to name the store entry %q", diffOut, want)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	for _, dest := range destinations {
		if _, err := os.Stat(dest); err != nil {
			t.Errorf("apply did not write %q that status and diff reported: %v", dest, err)
		}
	}
}

// Covers the other side of S7: a store all three commands read refuses all three
// the same way, instead of letting a report describe a plan apply would reject.
func TestStatusAndDiffRefuseAStoreWithCollidingDestinations(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, "foo", "plain\n")
	writeHomeFile(t, appDir, "foo.tmpl", "templated\n")

	for _, tc := range []struct {
		name string
		run  func() error
	}{
		{name: "status", run: func() error { return (&StatusCommand{}).Execute() }},
		{name: "diff", run: func() error { return (&DiffCommand{}).Execute() }},
		{name: "apply", run: func() error { return (&ApplyCommand{}).Execute() }},
	} {
		var err error
		captureStdout(t, func() { err = tc.run() })
		if err == nil {
			t.Fatalf("%s on a store with colliding destinations returned no error", tc.name)
		}
		for _, want := range []string{"`foo`", "`foo.tmpl`"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s error = %q, want it to name %s", tc.name, err, want)
			}
		}
	}

	if _, err := os.Stat(filepath.Join(home, "foo")); !os.IsNotExist(err) {
		t.Error("a colliding store was written to the home directory")
	}
}

// writeTemplateData seeds the store's template data file.
func writeTemplateData(t *testing.T, appDir, content string) {
	t.Helper()

	writeHomeFile(t, appDir, filepath.Join(stateDirName, "template-data.yaml"), content)
}

// Covers S3: the data file inside the store is what templates read, and it is
// never deployed because the state directory is already skipped.
func TestApplyRendersTemplatesWithTheStoreDataFile(t *testing.T) {
	home, appDir := sandbox(t)
	writeTemplateData(t, appDir, "theme: dark\neditor: nvim\n")
	writeHomeFile(t, appDir, ".config/theme.conf.tmpl", "theme = {{.theme}}\neditor = {{.editor}}\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".config", "theme.conf"))
	if err != nil {
		t.Fatalf("reading the rendered destination: %v", err)
	}
	if want := "theme = dark\neditor = nvim\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}

	if _, err := os.Stat(filepath.Join(home, stateDirName)); !os.IsNotExist(err) {
		t.Errorf("the store's state directory was deployed into the home directory")
	}
}

// Covers the S3 promise that apply, status and diff all see the same data: a
// template that needs a value must not fail a report, and the report must name
// the destination the data renders into.
func TestStatusAndDiffSeeTheSameTemplateData(t *testing.T) {
	home, appDir := sandbox(t)
	writeTemplateData(t, appDir, "theme: dark\n")
	writeHomeFile(t, appDir, ".config/theme.conf.tmpl", "theme = {{.theme}}\n")

	dest := filepath.Join(home, ".config", "theme.conf")

	statusOut := captureStdout(t, func() {
		if err := (&StatusCommand{}).Execute(); err != nil {
			t.Errorf("StatusCommand.Execute() returned error: %v", err)
		}
	})
	diffOut := captureStdout(t, func() {
		if err := (&DiffCommand{}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute() returned error: %v", err)
		}
	})

	if !strings.Contains(statusOut, dest) {
		t.Errorf("status output = %q, want it to name %q", statusOut, dest)
	}
	if !strings.Contains(diffOut, dest) {
		t.Errorf("diff output = %q, want it to name %q", diffOut, dest)
	}
}

// Covers S4 from the command side: with no data file a template that needs a
// value still refuses the whole run before the first write.
func TestApplyRefusesATemplateThatNeedsAbsentData(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".aa-normal", "editor = nvim\n")
	writeHomeFile(t, appDir, ".zz-needed.conf.tmpl", "email = {{.Email}}\n")

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(template needing absent data) = nil, want an error")
	}
	if !strings.Contains(err.Error(), "`.zz-needed.conf.tmpl`") {
		t.Errorf("error = %q, want it to name the store entry", err)
	}

	for _, rel := range []string{".aa-normal", ".zz-needed.conf"} {
		if _, err := os.Stat(filepath.Join(home, rel)); !os.IsNotExist(err) {
			t.Errorf("apply wrote %q before refusing the run", rel)
		}
	}
}

// Covers the other half of S4: a literal `<no value>` in the text is ordinary
// text and still reaches the home directory.
func TestApplyKeepsALiteralPlaceholderInATemplate(t *testing.T) {
	home, appDir := sandbox(t)
	content := "note: text/template prints <no value> for missing keys\n"
	writeHomeFile(t, appDir, ".vimrc.tmpl", content)

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".vimrc"))
	if err != nil {
		t.Fatalf("reading the applied file: %v", err)
	}
	if string(got) != content {
		t.Errorf("applied content = %q, want the literal placeholder kept as %q", string(got), content)
	}
}

// Covers S5: a data file that cannot be understood fails the whole plan, names
// the file and leaves the home directory untouched.
func TestApplyRefusesADataFileThatIsNotAMapping(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "sequence", content: "- theme\n- editor\n"},
		{name: "malformed", content: "theme: [unclosed\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, appDir := sandbox(t)
			writeTemplateData(t, appDir, tc.content)
			writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")

			err := (&ApplyCommand{}).Execute()
			if err == nil {
				t.Fatal("ApplyCommand.Execute(bad data file) = nil, want an error")
			}
			if want := filepath.Join(appDir, stateDirName, "template-data.yaml"); !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want it to name %q", err, want)
			}

			if _, err := os.Stat(filepath.Join(home, ".bashrc")); !os.IsNotExist(err) {
				t.Error("apply wrote a file even though the data file could not be read")
			}
		})
	}
}

// Covers the empty side of S5: a data file with no entries is the same as no
// data file, so a template that needs nothing is applied.
func TestApplyTreatsAnEmptyDataFileAsNoData(t *testing.T) {
	home, appDir := sandbox(t)
	writeTemplateData(t, appDir, "")
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(empty data file) returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading the applied file: %v", err)
	}
	if want := "export EDITOR=nvim\n"; string(got) != want {
		t.Errorf("applied content = %q, want %q", string(got), want)
	}
}

// S1 leaves a store entry named only `.tmpl` without a destination name. The
// refusal must name the entry the user can rename, not an empty path.
func TestApplyRefusesATemplateWithNoNameLeft(t *testing.T) {
	_, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".tmpl", "no destination\n")

	err := (&ApplyCommand{}).Execute()

	if err == nil {
		t.Fatal("ApplyCommand.Execute() with a store entry named only `.tmpl` = nil, want an error")
	}
	if !strings.Contains(err.Error(), "`.tmpl`") {
		t.Errorf("error = %q, want it to name the store entry `.tmpl`", err)
	}
}

// S6 covers one destination reached twice; a suffix can also make a template
// claim the path another entry needs as a directory. Baseline was valid (the
// template deployed as `.foo.tmpl`), so accepting it writes `~/.foo` as a file
// and only then fails on `~/.foo/.bashrc`, leaving the home directory changed.
func TestApplyRefusesADestinationAnotherEntryNeedsAsADirectory(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, "foo.tmpl", "rendered\n")
	writeHomeFile(t, appDir, "foo/.bashrc", "export A=1\n")

	err := (&ApplyCommand{}).Execute()

	if err == nil {
		t.Fatal("ApplyCommand.Execute() with a template claiming a directory = nil, want an error")
	}
	for _, want := range []string{"`foo.tmpl`", "`" + filepath.Join("foo", ".bashrc") + "`"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %s", err, want)
		}
	}
	if _, statErr := os.Stat(filepath.Join(home, "foo")); !os.IsNotExist(statErr) {
		t.Errorf("the refused run wrote %q into the home directory", "foo")
	}
}

// S1 drops the suffix, and what is left has to name a file: `dir/.tmpl` leaves a
// trailing separator and `..tmpl` leaves a dot, and neither may become a regular
// file where a directory belongs.
func TestApplyRefusesATemplateWhoseDestinationIsNotAFileName(t *testing.T) {
	for _, rel := range []string{"dir/.tmpl", "..tmpl", "dir/..tmpl"} {
		t.Run(rel, func(t *testing.T) {
			home, appDir := sandbox(t)
			writeHomeFile(t, appDir, rel, "no name\n")

			err := (&ApplyCommand{}).Execute()

			if err == nil {
				t.Fatalf("ApplyCommand.Execute() with store entry %q = nil, want an error", rel)
			}
			// The walk hands back the platform's separators, and the message names
			// the entry exactly as the walk saw it.
			if want := "`" + filepath.FromSlash(rel) + "`"; !strings.Contains(err.Error(), want) {
				t.Errorf("error = %q, want it to name the store entry %s", err, want)
			}
			if entries, readErr := os.ReadDir(home); readErr == nil && len(entries) != 0 {
				t.Errorf("the refused run wrote %v into the home directory", entries)
			}
		})
	}
}

// The separator is the platform's, so the trailing-separator rule follows it, and
// a backslash is only a separator where the platform says it is.
func TestNamesAFileUsesThePlatformSeparator(t *testing.T) {
	sep := string(filepath.Separator)

	for _, tc := range []struct {
		rel  string
		want bool
	}{
		{rel: ".bashrc", want: true},
		{rel: ".tmpl", want: true},
		{rel: "dir" + sep + ".tmpl", want: true},
		{rel: "dir" + sep + "sub" + sep + "conf", want: true},
		{rel: "", want: false},
		{rel: "dir" + sep, want: false},
		{rel: ".", want: false},
		{rel: "..", want: false},
		{rel: "dir" + sep + ".", want: false},
	} {
		if got := namesAFile(tc.rel); got != tc.want {
			t.Errorf("namesAFile(%q) = %v, want %v", tc.rel, got, tc.want)
		}
	}

	// POSIX keeps a backslash as an ordinary byte of a name, so an entry that ends
	// in one still names a file there and must not be refused.
	if runtime.GOOS != "windows" {
		for _, rel := range []string{"weird\\", "dir\\a"} {
			if !namesAFile(rel) {
				t.Errorf("namesAFile(%q) = false, want true on %s", rel, runtime.GOOS)
			}
		}
	}
}

// S1: the summary counts the actions it names, so a plan of known actions is
// summed without an error.
func TestCountByActionCountsEveryKnownAction(t *testing.T) {
	plan := Plan{
		{Rel: ".vimrc", Action: ActionCreate},
		{Rel: ".bashrc", Action: ActionOverwrite},
		{Rel: ".gitconfig", Action: ActionIdentical},
		{Rel: ".profile", Action: ActionIdentical},
	}

	create, overwrite, identical, err := plan.countByAction()
	if err != nil {
		t.Fatalf("countByAction() over known actions returned error: %v", err)
	}
	if create != 1 || overwrite != 1 || identical != 2 {
		t.Errorf("countByAction() = (%d, %d, %d), want (1, 1, 2)", create, overwrite, identical)
	}
}

// S1: a plan whose action the counter does not know is an invariant violation.
// It says so loudly instead of counting the entry as identical.
func TestCountByActionRefusesAnUnknownAction(t *testing.T) {
	plan := Plan{
		{Rel: ".vimrc", Action: ActionCreate},
		{Rel: ".tmpl", Action: Action(42)},
	}

	create, overwrite, identical, err := plan.countByAction()
	if err == nil {
		t.Fatalf("countByAction() with an unknown action = (%d, %d, %d), want an error", create, overwrite, identical)
	}
	for _, want := range []string{"`.tmpl`", "42"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %s", err, want)
		}
	}
}

// Two destinations that differ only by case are one file on Windows and on the
// macOS default, so a store that reaches them is refused there. Linux compares
// byte for byte, and refusing the same store there would be a false alarm.
func TestCheckDestinationsFoldsCaseWhereThePlatformDoes(t *testing.T) {
	plan := Plan{
		{Rel: ".Bashrc.tmpl", HomePath: "/home/u/.Bashrc"},
		{Rel: ".bashrc", HomePath: "/home/u/.bashrc"},
	}

	for _, goos := range []string{"windows", "darwin"} {
		err := plan.checkDestinationsFor(goos)
		if err == nil {
			t.Fatalf("checkDestinationsFor(%q) with two destinations differing only in case = nil, want an error", goos)
		}
		for _, want := range []string{"`.Bashrc.tmpl`", "`.bashrc`"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("checkDestinationsFor(%q) error = %q, want it to name %s", goos, err, want)
			}
		}
	}

	if err := plan.checkDestinationsFor("linux"); err != nil {
		t.Errorf("checkDestinationsFor(linux) with two destinations differing only in case = %v, want nil", err)
	}
}

// The parent/child rule folds case the same way: `Foo` and `foo/` are one
// directory on a case-insensitive platform.
func TestCheckDestinationsFoldsCaseForAParentConflict(t *testing.T) {
	plan := Plan{
		{Rel: "Foo.tmpl", HomePath: "/home/u/Foo"},
		{Rel: "foo/.bashrc", HomePath: "/home/u/foo/.bashrc"},
	}

	if err := plan.checkDestinationsFor("darwin"); err == nil {
		t.Error("checkDestinationsFor(darwin) with a case-only parent conflict = nil, want an error")
	}

	if err := plan.checkDestinationsFor("linux"); err != nil {
		t.Errorf("checkDestinationsFor(linux) with a case-only parent conflict = %v, want nil", err)
	}
}

// makeUnreadable clears a path's permission bits and puts them back when the
// test ends, so the temporary tree can still be removed and a failure message
// still read.
func makeUnreadable(t *testing.T, path string, mode os.FileMode) {
	t.Helper()

	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatalf("making %q unreadable: %v", path, err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, mode) })
}

// S5: an unreadable repository file names the store entry the user can act on,
// and not the absolute path it was read from. S6: that path would be the same
// file named a second time.
func TestApplyNamesTheStoreEntryWhenTheRepositoryFileCannotBeRead(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("the process reads files whose permission bits are cleared")
	}

	_, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".gitconfig", "[user]\n\tname = Someone\n")
	makeUnreadable(t, filepath.Join(appDir, ".gitconfig"), 0o644)

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(unreadable repository file) = nil, want an error")
	}

	message := err.Error()
	if !strings.Contains(message, "`.gitconfig`") {
		t.Errorf("error = %q, want it to name the store entry `.gitconfig`", message)
	}
	if strings.Contains(message, appDir) {
		t.Errorf("error = %q, want it to omit the absolute repository path", message)
	}
	if !errors.Is(err, iofs.ErrPermission) {
		t.Errorf("error = %v, want it to keep matching iofs.ErrPermission", err)
	}
}

// S5: the same holds for a template, whose bytes are read by the renderer.
func TestApplyNamesTheStoreEntryWhenTheTemplateCannotBeRead(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("the process reads files whose permission bits are cleared")
	}

	_, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".zz-theme.conf.tmpl", "theme = dark\n")
	makeUnreadable(t, filepath.Join(appDir, ".zz-theme.conf.tmpl"), 0o644)

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(unreadable template) = nil, want an error")
	}

	message := err.Error()
	if !strings.Contains(message, "`.zz-theme.conf.tmpl`") {
		t.Errorf("error = %q, want it to name the store entry `.zz-theme.conf.tmpl`", message)
	}
	if strings.Contains(message, appDir) {
		t.Errorf("error = %q, want it to omit the absolute repository path", message)
	}
}

// seedUnreadableDestination creates a home directory whose `.config` cannot be
// searched, so nothing inside it can be read, and returns an entry pointing into
// it.
func seedUnreadableDestination(t *testing.T) Entry {
	t.Helper()

	home, _ := sandbox(t)
	dir := filepath.Join(home, ".config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("creating the destination directory: %v", err)
	}
	makeUnreadable(t, dir, 0o755)

	return Entry{
		Rel:      filepath.Join(".config", "theme.conf"),
		HomePath: filepath.Join(dir, "theme.conf"),
	}
}

// S5: the failure is about the destination, not about the repository side. S6:
// the destination is named once, not once by the message and once by the
// operating system.
func TestApplySaysWhenTheDestinationCannotBeRead(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("the process reads files whose permission bits are cleared")
	}

	entry := seedUnreadableDestination(t)

	_, err := entry.destination()
	if err == nil {
		t.Fatal("Entry.destination() with an unreadable destination = nil, want an error")
	}

	message := err.Error()
	want := "can't read the destination `" + entry.HomePath + "`: lstat: permission denied"
	if message != want {
		t.Errorf("error = %q, want exactly %q", message, want)
	}
}

// S5: comparing a destination that cannot be read says the same.
func TestActionForSaysWhenTheDestinationCannotBeRead(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("the process reads files whose permission bits are cleared")
	}

	entry := seedUnreadableDestination(t)

	_, err := actionFor(entry, true)
	if err == nil {
		t.Fatal("actionFor() with an unreadable destination = nil, want an error")
	}

	message := err.Error()
	want := "can't read the destination `" + entry.HomePath + "`: stat: permission denied"
	if message != want {
		t.Errorf("error = %q, want exactly %q", message, want)
	}
}

// S6: a write that fails names the destination once. The temporary file the
// operating system created beside it is an implementation detail, not a second
// name for the file the user can act on.
func TestApplyNamesTheDestinationOnceWhenTheWriteFails(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("the process writes into a directory whose permission bits are cleared")
	}

	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".vimrc", "set number\n")

	// Readable and searchable but not writable, so the plan is built and only the
	// write fails.
	if err := os.Chmod(home, 0o555); err != nil {
		t.Fatalf("making the home directory read-only: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o755) })

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(read-only home) = nil, want an error")
	}

	message := err.Error()
	want := "can't write file `.vimrc`: can't create a temporary file for `" +
		filepath.Join(home, ".vimrc") + "`: open: permission denied"
	if message != want {
		t.Errorf("error = %q, want exactly %q", message, want)
	}
}
