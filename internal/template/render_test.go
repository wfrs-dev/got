package template

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/paths"
)

// sandbox points the home directory and the application directory at
// temporary paths so a test never reads or writes the real ones.
func sandbox(t *testing.T) (home, appDir string) {
	t.Helper()

	if runtime.GOOS == "windows" {
		t.Skip("the application directory is resolved from LOCALAPPDATA")
	}

	root := t.TempDir()
	home = filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("creating sandbox home: %v", err)
	}

	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "data"))

	appDir = fs.UserAppDir()
	if appDir == "" {
		t.Fatal("sandbox app directory could not be resolved")
	}

	return home, appDir
}

// writeRepoFile creates a file inside the repository at the given relative
// path and returns its absolute path.
func writeRepoFile(t *testing.T, appDir, rel, content string, mode os.FileMode) string {
	t.Helper()

	abs := filepath.Join(appDir, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("creating repository directory for %q: %v", rel, err)
	}
	if err := os.WriteFile(abs, []byte(content), mode); err != nil {
		t.Fatalf("writing repository file %q: %v", rel, err)
	}

	return abs
}

func TestRenderWritesToMirroredHomePath(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".bashrc", "export EDITOR={{.Editor}}\n", 0o644)

	if err := Render(".bashrc", map[string]string{"Editor": "nvim"}); err != nil {
		t.Fatalf("Render returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".bashrc"))
	if err != nil {
		t.Fatalf("reading rendered file: %v", err)
	}
	if want := "export EDITOR=nvim\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}
}

func TestRenderRejectsRepositoryAbsolutePath(t *testing.T) {
	_, appDir := sandbox(t)
	abs := writeRepoFile(t, appDir, ".gitconfig", "[user]\n", 0o644)

	// apply walks the repository and therefore holds absolute paths. Passing one
	// must fail loudly instead of panicking or writing outside the mirror.
	if err := Render(abs, nil); !errors.Is(err, paths.ErrNotRelative) {
		t.Errorf("Render(absolute repository path) = %v, want paths.ErrNotRelative", err)
	}
}

func TestRenderRejectsRepositoryAbsolutePathWhenRepositoryIsInsideHome(t *testing.T) {
	// The default XDG layout puts the repository under $HOME/.local/share/uchi, so
	// an absolute repository path is also inside the home directory. Resolving it
	// as user input would silently produce a doubled path instead of an error.
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("creating sandbox home: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")

	appDir := fs.UserAppDir()
	if appDir == "" {
		t.Fatal("app directory could not be resolved")
	}
	abs := writeRepoFile(t, appDir, ".gitconfig", "[user]\n", 0o644)

	if err := Render(abs, nil); !errors.Is(err, paths.ErrNotRelative) {
		t.Errorf("Render(absolute repository path inside home) = %v, want paths.ErrNotRelative", err)
	}
}

func TestRenderCreatesMissingParentDirectory(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".config/nvim/init.lua", "-- nvim\n", 0o644)

	if err := Render(".config/nvim/init.lua", nil); err != nil {
		t.Fatalf("Render returned error: %v", err)
	}

	if _, err := os.Stat(filepath.Join(home, ".config", "nvim", "init.lua")); err != nil {
		t.Errorf("rendered file was not created in the mirrored path: %v", err)
	}
}

func TestRenderPreservesSourceMode(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, "bin/script", "#!/bin/sh\n", 0o755)

	if err := Render("bin/script", nil); err != nil {
		t.Fatalf("Render returned error: %v", err)
	}

	info, err := os.Stat(filepath.Join(home, "bin", "script"))
	if err != nil {
		t.Fatalf("stating rendered file: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o755); got != want {
		t.Errorf("rendered file mode = %v, want %v", got, want)
	}
}

func TestRenderReturnsErrorOnBrokenTemplate(t *testing.T) {
	_, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".gitconfig", "{{ if }}\n", 0o644)

	if err := Render(".gitconfig", nil); err == nil {
		t.Error("Render(malformed template) = nil, want an error")
	}
}

func TestRenderRefusesUnresolvedTemplateData(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".gitconfig", "email = {{.Email}}\n", 0o644)

	if err := Render(".gitconfig", nil); err == nil {
		t.Fatal("Render(template needing absent data) = nil, want an error")
	}

	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); !os.IsNotExist(err) {
		t.Error("a file containing the unresolved placeholder was written to the home directory")
	}
}

// Covers the R2-002 gap: a source that already carries the literal placeholder
// must not exempt the whole template, so a mixed file still fails.
func TestRenderRefusesMixedLiteralPlaceholderAndMissingData(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".gitconfig", "note: <no value> means missing\nemail = {{.Email}}\n", 0o644)

	if err := Render(".gitconfig", nil); err == nil {
		t.Fatal("Render(literal placeholder plus missing data) = nil, want an error")
	}

	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); !os.IsNotExist(err) {
		t.Error("a file containing the unresolved placeholder was written to the home directory")
	}
}

// Covers the R2-002 residual: a literal placeholder that a branch never emits
// must not inflate the allowance for a real one.
func TestRenderRefusesPlaceholderFromUnemittedSourceLiteral(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".gitconfig", "{{range .Items}}<no value>{{end}}x = {{.Missing}}\n", 0o644)

	if err := Render(".gitconfig", map[string]any{"Items": []int{}}); err == nil {
		t.Fatal("Render(unemitted literal placeholder plus missing data) = nil, want an error")
	}

	if _, err := os.Stat(filepath.Join(home, ".gitconfig")); !os.IsNotExist(err) {
		t.Error("a file containing the unresolved placeholder was written to the home directory")
	}
}

// Covers the other R2-002 side: emitting the literal placeholder several times
// is ordinary text, not unresolved data.
func TestRenderAllowsARepeatedLiteralPlaceholder(t *testing.T) {
	home, appDir := sandbox(t)
	content := "{{define \"p\"}}<no value>{{end}}a{{template \"p\"}}b{{template \"p\"}}\n"
	writeRepoFile(t, appDir, ".vimrc", content, 0o644)

	if err := Render(".vimrc", nil); err != nil {
		t.Fatalf("Render(template emitting the literal placeholder twice) returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".vimrc"))
	if err != nil {
		t.Fatalf("reading rendered file: %v", err)
	}
	if want := "a<no value>b<no value>\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}
}

func TestRenderRejectsEscapePath(t *testing.T) {
	_, _ = sandbox(t)

	if err := Render("../../escape", nil); !errors.Is(err, paths.ErrNotRelative) {
		t.Errorf("Render(escape) = %v, want paths.ErrNotRelative", err)
	}
}

func TestRenderAllowsALiteralPlaceholderInAPlainFile(t *testing.T) {
	home, appDir := sandbox(t)
	content := "note: text/template prints <no value> for missing keys\n"
	writeRepoFile(t, appDir, ".vimrc", content, 0o644)

	if err := Render(".vimrc", nil); err != nil {
		t.Fatalf("Render(plain file with literal placeholder) returned error: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(home, ".vimrc"))
	if err != nil {
		t.Fatalf("reading rendered file: %v", err)
	}
	if string(got) != content {
		t.Errorf("rendered content = %q, want %q", string(got), content)
	}
}

func TestRenderDoesNotWidenAnExistingDestinationMode(t *testing.T) {
	home, appDir := sandbox(t)
	writeRepoFile(t, appDir, ".config/app/settings.conf", "theme = dark\n", 0o644)

	private := filepath.Join(home, ".config", "app", "settings.conf")
	if err := os.MkdirAll(filepath.Dir(private), 0o700); err != nil {
		t.Fatalf("creating private directory: %v", err)
	}
	if err := os.WriteFile(private, []byte("theme = dark\n"), 0o600); err != nil {
		t.Fatalf("seeding private file: %v", err)
	}

	if err := Render(".config/app/settings.conf", nil); err != nil {
		t.Fatalf("Render returned error: %v", err)
	}

	info, err := os.Stat(private)
	if err != nil {
		t.Fatalf("stating private file: %v", err)
	}
	if got, want := info.Mode().Perm(), os.FileMode(0o600); got != want {
		t.Errorf("existing destination mode = %v, want it left at %v", got, want)
	}
}
