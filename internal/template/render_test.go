package template

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wfrs-dev/got/internal/fs"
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

// renderRepoFile seeds a repository file and renders it, returning the bytes a
// caller would write to the home directory.
func renderRepoFile(t *testing.T, appDir, rel, content string, data any) ([]byte, error) {
	t.Helper()

	return RenderFile(writeRepoFile(t, appDir, rel, content, 0o644), data)
}

func TestRenderFileRendersTemplateData(t *testing.T) {
	_, appDir := sandbox(t)

	got, err := renderRepoFile(t, appDir, ".bashrc", "export EDITOR={{.Editor}}\n", map[string]string{"Editor": "nvim"})
	if err != nil {
		t.Fatalf("RenderFile returned error: %v", err)
	}
	if want := "export EDITOR=nvim\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}
}

func TestRenderFileReturnsErrorOnBrokenTemplate(t *testing.T) {
	_, appDir := sandbox(t)

	if _, err := renderRepoFile(t, appDir, ".gitconfig", "{{ if }}\n", nil); err == nil {
		t.Error("RenderFile(malformed template) = nil, want an error")
	}
}

func TestRenderFileRefusesUnresolvedTemplateData(t *testing.T) {
	_, appDir := sandbox(t)

	if _, err := renderRepoFile(t, appDir, ".gitconfig", "email = {{.Email}}\n", nil); err == nil {
		t.Error("RenderFile(template needing absent data) = nil, want an error")
	}
}

func TestRenderFileAllowsALiteralPlaceholderInAPlainFile(t *testing.T) {
	_, appDir := sandbox(t)
	content := "note: text/template prints <no value> for missing keys\n"

	got, err := renderRepoFile(t, appDir, ".vimrc", content, nil)
	if err != nil {
		t.Fatalf("RenderFile(plain file with literal placeholder) returned error: %v", err)
	}
	if string(got) != content {
		t.Errorf("rendered content = %q, want %q", string(got), content)
	}
}

// Covers the R2-002 side that a count-based guard got wrong: emitting the
// literal placeholder several times is ordinary text, not unresolved data.
func TestRenderFileAllowsARepeatedLiteralPlaceholder(t *testing.T) {
	_, appDir := sandbox(t)
	source := `{{define "p"}}<no value>{{end}}a{{template "p"}}b{{template "p"}}` + "\n"

	got, err := renderRepoFile(t, appDir, ".vimrc", source, nil)
	if err != nil {
		t.Fatalf("RenderFile(template emitting the literal placeholder twice) returned error: %v", err)
	}
	if want := "a<no value>b<no value>\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}
}

func TestRenderFileAllowsLiteralPlaceholderInAnEmittedBranch(t *testing.T) {
	_, appDir := sandbox(t)

	got, err := renderRepoFile(t, appDir, ".vimrc", "{{if true}}<no value>{{end}}\n", nil)
	if err != nil {
		t.Fatalf("RenderFile returned error: %v", err)
	}
	if want := "<no value>\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}
}

func TestRenderFileRefusesMixedLiteralPlaceholderAndMissingData(t *testing.T) {
	_, appDir := sandbox(t)
	source := "note: <no value> means missing\nemail = {{.Email}}\n"

	if _, err := renderRepoFile(t, appDir, ".gitconfig", source, nil); err == nil {
		t.Error("RenderFile(literal placeholder plus missing data) = nil, want an error")
	}
}

// Covers the R2-002 residual: a literal placeholder that a branch never emits
// must not excuse a real one.
func TestRenderFileRefusesPlaceholderFromUnemittedSourceLiteral(t *testing.T) {
	_, appDir := sandbox(t)
	source := "{{range .Items}}<no value>{{end}}x = {{.Missing}}\n"

	if _, err := renderRepoFile(t, appDir, ".gitconfig", source, map[string]any{"Items": []int{}}); err == nil {
		t.Error("RenderFile(unemitted literal placeholder plus missing data) = nil, want an error")
	}
}

// Covers the guard's safe direction: a placeholder assembled by an action is
// indistinguishable from an unresolved key, so it is refused rather than
// written into a live configuration.
func TestRenderFileRefusesPlaceholderAssembledAtRunTime(t *testing.T) {
	_, appDir := sandbox(t)

	if _, err := renderRepoFile(t, appDir, ".gitconfig", `{{printf "<no %s>" "value"}}`+"\n", nil); err == nil {
		t.Error("RenderFile(placeholder assembled at run time) = nil, want an error")
	}
}
