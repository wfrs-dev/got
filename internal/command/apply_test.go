package command

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// captureStdout runs fn while collecting everything written to os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating stdout pipe: %v", err)
	}

	saved := os.Stdout
	os.Stdout = writer

	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(reader)
		done <- string(data)
	}()

	fn()

	os.Stdout = saved
	if err := writer.Close(); err != nil {
		t.Fatalf("closing stdout pipe: %v", err)
	}

	return <-done
}

func TestApplyRendersTextFileIntoHomeMirror(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")

	cmd := ApplyCommand{}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading applied file: %v", err)
	}
	if want := "export EDITOR=nvim\n"; string(got) != want {
		t.Errorf("applied content = %q, want %q", string(got), want)
	}
}

func TestApplyCreatesMissingParentDirectoryInHome(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".config/nvim/init.lua", "-- nvim\n")

	cmd := ApplyCommand{}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".config", "nvim", "init.lua")); err != nil {
		t.Errorf("applied file was not created through the missing parent directory: %v", err)
	}
}

func TestApplyCopiesBinaryFileVerbatim(t *testing.T) {
	home, appDir := sandbox(t)
	content := "binary\x00payload"
	writeHomeFile(t, appDir, "bin/tool", content)

	cmd := ApplyCommand{}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, "bin", "tool"))
	if err != nil {
		t.Fatalf("reading applied binary: %v", err)
	}
	if string(got) != content {
		t.Errorf("applied binary = %q, want %q byte for byte", string(got), content)
	}
}

func TestApplyDryRunWritesNothingAndReportsThePlan(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, "bin/tool", "binary\x00payload")

	cmd := ApplyCommand{dryRun: true}
	out := captureStdout(t, func() {
		if err := cmd.Execute(); err != nil {
			t.Errorf("ApplyCommand.Execute() returned error: %v", err)
		}
	})

	for _, rel := range []string{".bashrc", "bin/tool"} {
		if _, err := os.Stat(filepath.Join(home, rel)); !os.IsNotExist(err) {
			t.Errorf("dry run created %q in the home directory", rel)
		}
	}

	for _, want := range []string{
		"[dry-run] would render " + filepath.Join(home, ".bashrc"),
		"[dry-run] would copy " + filepath.Join(home, "bin", "tool"),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("dry run output = %q, want it to contain %q", out, want)
		}
	}
}

// Covers R4-002: a template that cannot render must stop the run before any
// other file reaches the home directory, instead of leaving it half applied.
func TestApplyWritesNothingWhenAnyTemplateFails(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".aa-normal", "editor = nvim\n")
	writeHomeFile(t, appDir, ".zz-broken", "{{ if }}\n")

	if err := (&ApplyCommand{}).Execute(); err == nil {
		t.Fatal("ApplyCommand.Execute(broken template) = nil, want an error")
	}

	if _, err := os.Stat(filepath.Join(home, ".aa-normal")); !os.IsNotExist(err) {
		t.Error("apply wrote a file before failing on a later broken template")
	}
}

// Covers the skip case the plan has to distinguish: a file that already matches
// is reported but never rewritten.
func TestApplyLeavesAnIdenticalFileUntouched(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	applied := filepath.Join(home, ".bashrc")
	before, err := os.Stat(applied)
	if err != nil {
		t.Fatalf("stating applied file: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("second ApplyCommand.Execute() returned error: %v", err)
	}

	after, err := os.Stat(applied)
	if err != nil {
		t.Fatalf("stating applied file after the second run: %v", err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("apply rewrote a file that already matched the repository")
	}
}

// Covers a destination that exists but cannot be read: because it cannot be
// compared it must be overwritten, otherwise a write-only file could never be
// updated.
func TestApplyUpdatesAWriteOnlyDestination(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions, so nothing is write-only")
	}

	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".wonly", "new = 1\n")

	writeHomeFile(t, home, ".wonly", "old = 1\n")
	destination := filepath.Join(home, ".wonly")
	if err := os.Chmod(destination, 0o200); err != nil {
		t.Fatalf("making the destination write-only: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(write-only destination) returned error: %v", err)
	}

	if err := os.Chmod(destination, 0o600); err != nil {
		t.Fatalf("restoring read permission on the destination: %v", err)
	}

	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("reading the updated destination: %v", err)
	}
	if want := "new = 1\n"; string(got) != want {
		t.Errorf("destination content = %q, want it updated to %q", string(got), want)
	}
}

// Pins the mode rules the plan writer must keep: the source mode applies when a
// file is created, and an existing destination keeps the mode it already had.
func TestApplyModeRules(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, "bin/tool", "#!/bin/sh\necho hi\n")
	writeHomeFile(t, appDir, ".netrc", "machine a login b\n")

	if err := os.Chmod(filepath.Join(appDir, "bin", "tool"), 0o755); err != nil {
		t.Fatalf("making the source executable: %v", err)
	}

	private := filepath.Join(home, ".netrc")
	if err := os.WriteFile(private, []byte("machine old login old\n"), 0o600); err != nil {
		t.Fatalf("seeding private destination: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	created, err := os.Stat(filepath.Join(home, "bin", "tool"))
	if err != nil {
		t.Fatalf("stating created file: %v", err)
	}
	if got, want := created.Mode().Perm(), os.FileMode(0o755); got != want {
		t.Errorf("created file mode = %v, want the source mode %v", got, want)
	}

	kept, err := os.Stat(private)
	if err != nil {
		t.Fatalf("stating existing destination: %v", err)
	}
	if got, want := kept.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("existing destination mode = %v, want it left at %v", got, want)
	}

	got, err := os.ReadFile(private)
	if err != nil {
		t.Fatalf("reading existing destination: %v", err)
	}
	if want := "machine a login b\n"; string(got) != want {
		t.Errorf("existing destination content = %q, want it updated to %q", string(got), want)
	}
}

func TestApplyReportsBrokenTemplateInsteadOfPanicking(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".gitconfig", "{{ if }}\n")

	cmd := ApplyCommand{}
	if err := cmd.Execute(); err == nil {
		t.Fatal("ApplyCommand.Execute(broken template) = nil, want an error")
	}

	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); !os.IsNotExist(err) {
		t.Error("a file was written to the home directory for a broken template")
	}
}

// Covers the error text of a template failure: it must name the
// repository-relative file and never leak the absolute repository path.
func TestApplyNamesTheRepositoryFileInTemplateErrors(t *testing.T) {
	_, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".zz-broken", "{{ if }}\n")

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(broken template) = nil, want an error")
	}

	message := err.Error()
	if !strings.Contains(message, "`.zz-broken`") {
		t.Errorf("error = %q, want it to name the repository file `.zz-broken`", message)
	}
	if strings.Contains(message, appDir) {
		t.Errorf("error = %q, want it to omit the absolute repository path", message)
	}
}

// Covers the error text of a destination that is a directory: it must still name
// the repository-relative file.
func TestApplyNamesTheRepositoryFileWhenTheDestinationIsADirectory(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".cfg", "theme = dark\n")

	if err := os.MkdirAll(filepath.Join(home, ".cfg"), 0o755); err != nil {
		t.Fatalf("creating a directory at the mirrored path: %v", err)
	}

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(destination is a directory) = nil, want an error")
	}

	if message := err.Error(); !strings.Contains(message, "`.cfg`") {
		t.Errorf("error = %q, want it to name the repository file `.cfg`", message)
	}
}

func TestApplyReportsNothingToDoOnEmptyRepository(t *testing.T) {
	sandbox(t)

	cmd := ApplyCommand{}
	err := cmd.Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(empty repository) = nil, want an error")
	}
	if !strings.Contains(err.Error(), "nothing to do") {
		t.Errorf("error = %q, want it to say there is nothing to do", err)
	}
}

func TestApplyDoesNotOverwriteHomeWithPlaceholderForMissingData(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".gitconfig", "email = {{.Email}}\n")
	writeHomeFile(t, home, ".gitconfig", "email = real@example.com\n")

	cmd := ApplyCommand{}
	if err := cmd.Execute(); err == nil {
		t.Fatal("ApplyCommand.Execute(template needing absent data) = nil, want an error")
	}

	got, err := os.ReadFile(filepath.Join(home, ".gitconfig"))
	if err != nil {
		t.Fatalf("reading home file: %v", err)
	}
	if want := "email = real@example.com\n"; string(got) != want {
		t.Errorf("home config = %q, want it left intact as %q", string(got), want)
	}
}

func TestApplyDoesNotMirrorTheRepositoryVCSMetadata(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".git/config", "[core]\n\trepositoryformatversion = 0\n")

	cmd := ApplyCommand{}
	if err := cmd.Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".git", "config")); !os.IsNotExist(err) {
		t.Error("apply wrote the repository's own .git directory into the home directory")
	}
}

// Covers the over-reach gap: only the repository root .git is skipped, so a
// nested .git directory is still deployed.
func TestApplyDeploysNestedGitDirectory(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".git/config", "[core]\n\trepositoryformatversion = 0\n")
	writeHomeFile(t, appDir, ".config/foo/.git/x", "nested\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".git")); !os.IsNotExist(err) {
		t.Error("apply wrote the repository root .git into the home directory")
	}
	got, err := os.ReadFile(filepath.Join(home, ".config", "foo", ".git", "x"))
	if err != nil {
		t.Fatalf("nested .git file was not deployed: %v", err)
	}
	if want := "nested\n"; string(got) != want {
		t.Errorf("nested .git file = %q, want %q", string(got), want)
	}
}

// Covers a repository that is a linked worktree or a submodule, where .git is a
// file instead of a directory.
func TestApplySkipsRepositoryDotGitFile(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".git", "gitdir: /somewhere/else\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".git")); !os.IsNotExist(err) {
		t.Error("apply mirrored the repository's .git file into the home directory")
	}
}

func TestApplyCannotWriteOutsideHomeThroughSymlinkedParent(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".config/nvim/init.lua", "-- nvim\n")

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err == nil {
		t.Fatal("ApplyCommand.Execute(symlinked home parent) = nil, want an error")
	}

	if _, err := os.Stat(filepath.Join(outside, "nvim", "init.lua")); err == nil {
		t.Error("apply wrote outside the home directory through the symbolic link")
	}
}

func TestAddCannotWriteOutsideRepositoryThroughSymlinkedParent(t *testing.T) {
	_, appDir := sandbox(t)

	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(appDir, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if err := (AddCommand{path: ".config/newfile"}).Execute(); err == nil {
		t.Fatal("AddCommand.Execute(symlinked repository parent) = nil, want an error")
	}

	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatalf("reading the link target: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("add wrote %d entries outside the repository", len(entries))
	}
}
