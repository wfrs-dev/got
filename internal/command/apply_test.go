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

func TestApplyRendersTemplateIntoHomeMirror(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")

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

// Covers the progress line a binary deploy used to print through fs.Copy:
// writing a regular copy-kind entry must still announce itself, in the shape
// `copy` prints it, with "~/" for a destination inside the home directory.
func TestApplyAnnouncesABinaryItDeploys(t *testing.T) {
	home, appDir := sandbox(t)
	content := "binary\x00payload"
	writeHomeFile(t, appDir, "bin/tool", content)

	out := captureStdout(t, func() {
		if err := (&ApplyCommand{}).Execute(); err != nil {
			t.Errorf("ApplyCommand.Execute() returned error: %v", err)
		}
	})

	// The source lives outside the home directory, so it keeps its full path.
	source := filepath.Join(appDir, "bin", "tool")
	for _, want := range []string{source, "~/bin/tool"} {
		if !strings.Contains(out, want) {
			t.Errorf("apply output = %q, want it to name %q", out, want)
		}
	}

	got, err := os.ReadFile(filepath.Join(home, "bin", "tool"))
	if err != nil {
		t.Fatalf("reading applied binary: %v", err)
	}
	if string(got) != content {
		t.Errorf("applied binary = %q, want %q byte for byte", string(got), content)
	}
}

// Covers the other side of the rule: a rendered text file and a binary whose
// destination already matches write nothing worth announcing, so the run stays
// silent.
func TestApplyStaysSilentForTextAndUnchangedFiles(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")

	content := "binary\x00payload"
	writeHomeFile(t, appDir, "bin/tool", content)
	writeHomeFile(t, home, "bin/tool", content)

	out := captureStdout(t, func() {
		if err := (&ApplyCommand{}).Execute(); err != nil {
			t.Errorf("ApplyCommand.Execute() returned error: %v", err)
		}
	})

	if out != "" {
		t.Errorf("apply output = %q, want it empty", out)
	}
}

func TestApplyDryRunWritesNothingAndReportsThePlan(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc.tmpl", "export EDITOR=nvim\n")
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
	writeHomeFile(t, appDir, ".zz-broken.tmpl", "{{ if }}\n")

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
	if permissionBitsAreIgnored(t) {
		t.Skip("permission bits are ignored here, so nothing is write-only")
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
	writeHomeFile(t, appDir, ".gitconfig.tmpl", "{{ if }}\n")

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
	writeHomeFile(t, appDir, ".zz-broken.tmpl", "{{ if }}\n")

	err := (&ApplyCommand{}).Execute()
	if err == nil {
		t.Fatal("ApplyCommand.Execute(broken template) = nil, want an error")
	}

	message := err.Error()
	if !strings.Contains(message, "`.zz-broken.tmpl`") {
		t.Errorf("error = %q, want it to name the repository file `.zz-broken.tmpl`", message)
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
	writeHomeFile(t, appDir, ".gitconfig.tmpl", "email = {{.Email}}\n")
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

// seedOutsideFile creates a file outside the home directory whose content and
// mode must survive an apply, and returns its path.
func seedOutsideFile(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "outside.conf")
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("seeding the outside file: %v", err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatalf("setting the outside file mode: %v", err)
	}

	return path
}

// assertOutsideFileUntouched checks that a file outside the home directory kept
// the bytes and the mode it had before the apply.
func assertOutsideFileUntouched(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the outside file: %v", err)
	}
	if string(got) != content {
		t.Errorf("outside file = %q, want it untouched as %q", string(got), content)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stating the outside file: %v", err)
	}
	if got := info.Mode().Perm(); got != mode {
		t.Errorf("outside file mode = %v, want it untouched as %v", got, mode)
	}
}

// Covers the hard-link case for a rendered (text) destination: $HOME/.x can be
// a hard link to a file outside the home directory, so writing through the
// destination inode would put the repository bytes into that outside file while
// still reporting success. The linked destination carries the outside file's
// bytes, which differ from the repository's, so the plan has to overwrite it.
func TestApplyBreaksHardLinkForTextDestination(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".hardlink-conf.tmpl", "editor = nvim\n")

	outsideContent := "OUTSIDE = keep\n"
	outsideMode := os.FileMode(0o640)
	outside := seedOutsideFile(t, outsideContent, outsideMode)

	destination := filepath.Join(home, ".hardlink-conf")
	if err := os.Link(outside, destination); err != nil {
		t.Skipf("hard links are not available: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(hard linked text destination) returned error: %v", err)
	}

	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("reading the applied destination: %v", err)
	}
	if want := "editor = nvim\n"; string(got) != want {
		t.Errorf("destination content = %q, want %q", string(got), want)
	}

	assertOutsideFileUntouched(t, outside, outsideContent, outsideMode)
}

// Covers the hard-link case for a copied (binary) destination, which travels
// through the copy kind instead of the render kind.
func TestApplyBreaksHardLinkForBinaryDestination(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, "bin/tool", "binary\x00payload")

	outsideContent := "BINARY-OUTSIDE\x00keep"
	outsideMode := os.FileMode(0o640)
	outside := seedOutsideFile(t, outsideContent, outsideMode)

	destination := filepath.Join(home, "bin", "tool")
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatalf("creating the destination directory: %v", err)
	}
	if err := os.Link(outside, destination); err != nil {
		t.Skipf("hard links are not available: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(hard linked binary destination) returned error: %v", err)
	}

	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("reading the applied binary destination: %v", err)
	}
	if want := "binary\x00payload"; string(got) != want {
		t.Errorf("destination content = %q, want %q byte for byte", string(got), want)
	}

	assertOutsideFileUntouched(t, outside, outsideContent, outsideMode)
}

// Guards the mode rule across the inode replacement: an existing destination
// keeps the mode it already had, so a private 0600 config never widens even
// though its content is replaced.
func TestApplyPreservesExistingModeWhenBreakingHardLink(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".private-conf", "token = new\n")

	destination := filepath.Join(home, ".private-conf")
	if err := os.WriteFile(destination, []byte("token = old\n"), 0o600); err != nil {
		t.Fatalf("seeding the existing destination: %v", err)
	}
	if err := os.Chmod(destination, 0o600); err != nil {
		t.Fatalf("setting the existing destination mode: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(existing private destination) returned error: %v", err)
	}

	info, err := os.Stat(destination)
	if err != nil {
		t.Fatalf("stating the existing destination: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("existing destination mode = %v, want it left at %v", got, want)
	}

	got, err := os.ReadFile(destination)
	if err != nil {
		t.Fatalf("reading the existing destination: %v", err)
	}
	if want := "token = new\n"; string(got) != want {
		t.Errorf("existing destination content = %q, want it updated to %q", string(got), want)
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

// Covers the destination that is a symbolic link resolving inside the home
// directory, which is the common `~/.bashrc -> ~/dotfiles/bashrc` layout. The
// link is not a hard link, so writing through it cannot reach a file outside the
// home directory: the link must survive and its target must receive the bytes.
func TestApplyKeepsASymlinkedDestinationInsideHome(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".conf", "new = 1\n")

	writeHomeFile(t, home, "target/real-conf", "old = 1\n")
	destination := filepath.Join(home, ".conf")
	if err := os.Symlink(filepath.Join("target", "real-conf"), destination); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(symlinked destination) returned error: %v", err)
	}

	info, err := os.Lstat(destination)
	if err != nil {
		t.Fatalf("stating the destination: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("destination mode = %v, want it left as a symbolic link", info.Mode())
	}

	got, err := os.ReadFile(filepath.Join(home, "target", "real-conf"))
	if err != nil {
		t.Fatalf("reading the link target: %v", err)
	}
	if want := "new = 1\n"; string(got) != want {
		t.Errorf("link target content = %q, want %q", string(got), want)
	}
}

// Covers a dangling symbolic link whose target stays inside the home directory:
// the link has no inode to compare or replace, so the target file has to be
// created through the link.
// A dangling symbolic link inside the home directory stays refused when the plan is
// built: paths.withinRealRoot cannot resolve a link whose target does not exist yet,
// and loosening that containment check to support it would trade a rare layout for
// the escape guard that protects the whole mirror. The refusal is explicit:
// "can't resolve `<home>/.dangling`: ... no such file or directory".

// Guards the mode rule across the link: an existing link target keeps the mode
// it already had, so a private 0600 config never widens because it is reached
// through a symbolic link.
func TestApplyPreservesTheModeOfASymlinkTarget(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".private-conf", "token = new\n")

	writeHomeFile(t, home, "target/private-conf", "token = old\n")
	target := filepath.Join(home, "target", "private-conf")
	if err := os.Chmod(target, 0o600); err != nil {
		t.Fatalf("setting the link target mode: %v", err)
	}

	destination := filepath.Join(home, ".private-conf")
	if err := os.Symlink(filepath.Join("target", "private-conf"), destination); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute(symlinked private destination) returned error: %v", err)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stating the link target: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("link target mode = %v, want it left at %v", got, want)
	}

	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading the link target: %v", err)
	}
	if want := "token = new\n"; string(got) != want {
		t.Errorf("link target content = %q, want it updated to %q", string(got), want)
	}
}

// snapshotDir returns the single backup snapshot an apply run created under the
// application directory, and fails when there is not exactly one.
func snapshotDir(t *testing.T, appDir string) string {
	t.Helper()

	root := filepath.Join(appDir, ".got", "backups")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("reading the backup directory %q: %v", root, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if len(names) != 1 {
		t.Fatalf("backup snapshots = %v, want exactly one", names)
	}

	return filepath.Join(root, names[0])
}

// assertNoBackupSnapshot fails when apply created a snapshot even though the run
// had nothing to overwrite.
func assertNoBackupSnapshot(t *testing.T, appDir string) {
	t.Helper()

	root := filepath.Join(appDir, ".got", "backups")
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("apply created the backup directory %q without overwriting anything", root)
	}
}

// Guards the promise that a file the run replaces is recoverable: the previous
// content is kept under the application directory, not thrown away.
func TestApplyBacksUpTheFileItOverwrites(t *testing.T) {
	for _, tc := range []struct {
		name    string
		store   string
		dest    string
		old     string
		current string
	}{
		{
			name:    "rendered text",
			store:   ".bashrc.tmpl",
			dest:    ".bashrc",
			old:     "export EDITOR=vi\n",
			current: "export EDITOR=nvim\n",
		},
		{name: "copied binary", store: "bin/tool", dest: "bin/tool", old: "old\x00payload", current: "new\x00payload"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, appDir := sandbox(t)
			writeHomeFile(t, appDir, tc.store, tc.current)
			writeHomeFile(t, home, tc.dest, tc.old)

			if err := (&ApplyCommand{}).Execute(); err != nil {
				t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
			}

			applied, err := os.ReadFile(filepath.Join(home, tc.dest))
			if err != nil {
				t.Fatalf("reading the applied destination: %v", err)
			}
			if string(applied) != tc.current {
				t.Errorf("destination content = %q, want %q", string(applied), tc.current)
			}

			backed, err := os.ReadFile(filepath.Join(snapshotDir(t, appDir), tc.dest))
			if err != nil {
				t.Fatalf("reading the backup: %v", err)
			}
			if string(backed) != tc.old {
				t.Errorf("backup content = %q, want the previous content %q", string(backed), tc.old)
			}
		})
	}
}

// A restore has to give the file back as it was, so the backup keeps the mode
// the destination had before the overwrite.
func TestApplyBackupKeepsTheDestinationMode(t *testing.T) {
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

	info, err := os.Stat(filepath.Join(snapshotDir(t, appDir), ".secret-conf"))
	if err != nil {
		t.Fatalf("stating the backup: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("backup mode = %v, want the destination's previous mode %v", got, want)
	}
}

// A run that only creates files and leaves the rest untouched has nothing to
// preserve, so it starts no snapshot at all.
func TestApplyStartsNoSnapshotWithoutOverwrites(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, appDir, ".gitconfig", "[user]\n\tname = Someone\n")

	writeHomeFile(t, home, ".gitconfig", "[user]\n\tname = Someone\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	assertNoBackupSnapshot(t, appDir)
}

// A destination reached through a symbolic link keeps the link, so what changes
// is the target: the previous target content is what a restore needs.
func TestApplyBacksUpTheSymlinkTargetItOverwrites(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".link-conf", "token = new\n")

	writeHomeFile(t, home, "target/link-conf", "token = old\n")
	destination := filepath.Join(home, ".link-conf")
	if err := os.Symlink(filepath.Join("target", "link-conf"), destination); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	backed, err := os.ReadFile(filepath.Join(snapshotDir(t, appDir), ".link-conf"))
	if err != nil {
		t.Fatalf("reading the backup: %v", err)
	}
	if want := "token = old\n"; string(backed) != want {
		t.Errorf("backup content = %q, want the link target's previous content %q", string(backed), want)
	}
}

// The backup is the safety net for the whole run, so a snapshot that cannot be
// started stops the run before the first overwrite reaches the home directory.
func TestApplyWritesNothingWhenTheSnapshotFails(t *testing.T) {
	if permissionBitsAreIgnored(t) {
		t.Skip("permission bits are ignored here, so the snapshot cannot be made to fail")
	}

	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	root := filepath.Join(appDir, ".got", "backups")
	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		t.Fatalf("creating the state directory: %v", err)
	}
	if err := os.Mkdir(root, 0o500); err != nil {
		t.Fatalf("creating a read-only backup directory: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	if err := (&ApplyCommand{}).Execute(); err == nil {
		t.Fatal("ApplyCommand.Execute() with an unusable backup directory returned no error")
	}

	got, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading the untouched destination: %v", err)
	}
	if want := "export EDITOR=vi\n"; string(got) != want {
		t.Errorf("destination content = %q, want it left at %q", string(got), want)
	}
}

// A dry run has to report the snapshot it would start, or the user cannot tell
// whether apply would touch anything recoverable.
func TestApplyDryRunReportsTheSnapshot(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	out := captureStdout(t, func() {
		if err := (&ApplyCommand{dryRun: true}).Execute(); err != nil {
			t.Errorf("ApplyCommand.Execute(dry-run) returned error: %v", err)
		}
	})

	if want := "would back up " + filepath.Join(home, ".bashrc"); !strings.Contains(out, want) {
		t.Errorf("dry run output = %q, want it to contain %q", out, want)
	}
	assertNoBackupSnapshot(t, appDir)
}

// The snapshot lives inside the repository's own directory, so the plan must not
// treat it as a dotfile to deploy: mirroring it would copy the backup into the
// home directory and back up the backups on every later run.
func TestApplyDoesNotMirrorItsOwnBackups(t *testing.T) {
	home, appDir := sandbox(t)
	writeHomeFile(t, appDir, ".bashrc", "export EDITOR=nvim\n")
	writeHomeFile(t, home, ".bashrc", "export EDITOR=vi\n")

	if err := (&ApplyCommand{}).Execute(); err != nil {
		t.Fatalf("ApplyCommand.Execute() returned error: %v", err)
	}

	out := captureStdout(t, func() {
		if err := (&ApplyCommand{}).Execute(); err != nil {
			t.Errorf("second ApplyCommand.Execute() returned error: %v", err)
		}
	})

	if out != "" {
		t.Errorf("second apply output = %q, want it empty", out)
	}

	for _, rel := range []string{"backups", ".got"} {
		if _, err := os.Stat(filepath.Join(home, rel)); !os.IsNotExist(err) {
			t.Errorf("second apply mirrored the repository's %q into the home directory", rel)
		}
	}

	// One snapshot from the run that overwrote something; the second run
	// overwrites nothing and must not add another.
	snapshotDir(t, appDir)
}
