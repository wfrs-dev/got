package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// seedMixedStore fills a store and a home directory so every action shows up:
// one file missing from home, one that differs, one that already matches.
func seedMixedStore(t *testing.T) (home, appDir string) {
	t.Helper()

	home, appDir = sandbox(t)

	writeHomeFile(t, appDir, ".vimrc", "set number\n")
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".gitconfig", "[user]\n\tname = Someone\n")

	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")
	writeHomeFile(t, home, ".gitconfig", "[user]\n\tname = Someone\n")

	return home, appDir
}

// assertHomeUntouched fails when anything below the home directory changed.
func assertHomeUntouched(t *testing.T, home string, want map[string]string) {
	t.Helper()

	for rel, content := range want {
		got, err := os.ReadFile(filepath.Join(home, rel))
		if err != nil {
			t.Fatalf("reading %q: %v", rel, err)
		}
		if string(got) != content {
			t.Errorf("%q content = %q, want it left at %q", rel, string(got), content)
		}
	}

	entries, err := os.ReadDir(home)
	if err != nil {
		t.Fatalf("reading the home directory: %v", err)
	}
	if len(entries) != len(want) {
		names := make([]string, 0, len(entries))
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		t.Errorf("home directory holds %v, want only %d files", names, len(want))
	}
}

// status answers "what would apply do" for every entry, including the ones it
// would leave alone, which is the question apply itself cannot answer without
// writing.
func TestStatusReportsEveryAction(t *testing.T) {
	home, _ := seedMixedStore(t)

	out := captureStdout(t, func() {
		if err := (&StatusCommand{}).Execute(); err != nil {
			t.Errorf("StatusCommand.Execute() returned error: %v", err)
		}
	})

	for _, want := range []string{
		"create      " + filepath.Join(home, ".vimrc"),
		"overwrite   " + filepath.Join(home, ".bashrc"),
		"identical   " + filepath.Join(home, ".gitconfig"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("status output = %q, want it to contain %q", out, want)
		}
	}

	if want := "1 to create, 1 to overwrite, 1 unchanged"; !strings.Contains(out, want) {
		t.Errorf("status output = %q, want the summary %q", out, want)
	}
}

// status is read-only: it reports and writes nothing, not even a backup.
func TestStatusWritesNothing(t *testing.T) {
	home, appDir := seedMixedStore(t)

	captureStdout(t, func() {
		if err := (&StatusCommand{}).Execute(); err != nil {
			t.Errorf("StatusCommand.Execute() returned error: %v", err)
		}
	})

	assertHomeUntouched(t, home, map[string]string{
		".bashrc":    "export EDITOR=vi\n",
		".gitconfig": "[user]\n\tname = Someone\n",
	})

	if _, err := os.Stat(filepath.Join(appDir, ".got")); !os.IsNotExist(err) {
		t.Error("status created the store's state directory")
	}
}

// An empty store is not an error for a question about it.
func TestStatusOnAnEmptyStore(t *testing.T) {
	_, _ = sandbox(t)

	out := captureStdout(t, func() {
		if err := (&StatusCommand{}).Execute(); err != nil {
			t.Errorf("StatusCommand.Execute() on an empty store returned error: %v", err)
		}
	})

	if want := "0 files"; !strings.Contains(out, want) {
		t.Errorf("status output = %q, want the summary %q", out, want)
	}
}

// diff answers the narrower question: what does this run change, and which store
// entry does each destination come from.
func TestDiffReportsOnlyWhatChanges(t *testing.T) {
	home, _ := seedMixedStore(t)

	out := captureStdout(t, func() {
		if err := (&DiffCommand{}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute() returned error: %v", err)
		}
	})

	for _, want := range []string{
		"create      " + filepath.Join(home, ".vimrc") + "  <- .vimrc",
		"overwrite   " + filepath.Join(home, ".bashrc") + "  <- .bashrc",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diff output = %q, want it to contain %q", out, want)
		}
	}

	if strings.Contains(out, ".gitconfig") {
		t.Errorf("diff output = %q, want it to leave the unchanged file out", out)
	}

	if want := "2 file(s) would change"; !strings.Contains(out, want) {
		t.Errorf("diff output = %q, want the summary %q", out, want)
	}
}

// The summary cannot show content, so the command says which one can.
func TestDiffPointsAtGitDiff(t *testing.T) {
	_, _ = seedMixedStore(t)

	out := captureStdout(t, func() {
		if err := (&DiffCommand{}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute() returned error: %v", err)
		}
	})

	if want := "got diff --git"; !strings.Contains(out, want) {
		t.Errorf("diff output = %q, want it to name %q", out, want)
	}
}

// diff is read-only too.
func TestDiffWritesNothing(t *testing.T) {
	home, appDir := seedMixedStore(t)

	captureStdout(t, func() {
		if err := (&DiffCommand{}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute() returned error: %v", err)
		}
	})

	assertHomeUntouched(t, home, map[string]string{
		".bashrc":    "export EDITOR=vi\n",
		".gitconfig": "[user]\n\tname = Someone\n",
	})

	if _, err := os.Stat(filepath.Join(appDir, ".got")); !os.IsNotExist(err) {
		t.Error("diff created the store's state directory")
	}
}

// gitDiffStore prepares a store that is a git repository with one uncommitted
// change, and returns nothing; the tests run the command against it.
func gitDiffStore(t *testing.T, appDir string) {
	t.Helper()

	git := func(args ...string) {
		full := append([]string{"-C", appDir, "-c", "user.name=got", "-c", "user.email=got@example.com"}, args...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	git("init", "--quiet")
	git("add", ".")
	git("commit", "--quiet", "-m", "seed")

	writeHomeFile(t, appDir, ".vimrc", "set number\nset relativenumber\n")
}

// With --git the command runs `git diff` in the store, which is the only view
// that shows the store's own uncommitted edits.
func TestDiffGitRunsGitDiffInTheStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git is not available: %v", err)
	}

	_, appDir := seedMixedStore(t)
	gitDiffStore(t, appDir)

	out := captureStdout(t, func() {
		if err := (&DiffCommand{git: true}).Execute(); err != nil {
			t.Errorf("DiffCommand.Execute(--git) returned error: %v", err)
		}
	})

	if !strings.Contains(out, "+set relativenumber") {
		t.Errorf("diff --git output = %q, want the store's uncommitted change", out)
	}
}

// A store that is not a git repository gets an explanation, not a raw git error.
func TestDiffGitExplainsANonGitStore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git is not available: %v", err)
	}

	_, _ = seedMixedStore(t)

	err := (&DiffCommand{git: true}).Execute()
	if err == nil {
		t.Fatal("DiffCommand.Execute(--git) on a store without git returned no error")
	}
	if !strings.Contains(err.Error(), "not a git repository") {
		t.Errorf("error = %q, want it to explain the store is not a git repository", err)
	}
}

// A store that cannot be applied cannot be reported either: the report comes
// from the same plan, so it fails the same way instead of describing a plan that
// apply would refuse.
func TestStatusRefusesAStoreThatCannotBeRendered(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".gitconfig", "{{ if }}\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	for _, tc := range []struct {
		name string
		run  func() error
	}{
		{name: "status", run: func() error { return (&StatusCommand{}).Execute() }},
		{name: "diff", run: func() error { return (&DiffCommand{}).Execute() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.run(); err == nil {
				t.Fatalf("%s on a store with a broken template returned no error", tc.name)
			}
		})
	}

	assertHomeUntouched(t, home, map[string]string{".bashrc": "export EDITOR=vi\n"})
}
