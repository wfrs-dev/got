package template

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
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

	appDir, err := fs.UserAppDir()
	if err != nil {
		t.Fatalf("resolving the sandbox app directory: %v", err)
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

// writeDataFile seeds a template data file at dir with the given content and
// returns its path.
func writeDataFile(t *testing.T, dir, content string) string {
	t.Helper()

	path := filepath.Join(dir, "template-data.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing the data file: %v", err)
	}

	return path
}

// renderWithDataFile loads the data at path and renders source with it, which is
// how a command uses the loader.
func renderWithDataFile(t *testing.T, appDir, source, dataPath string) ([]byte, error) {
	t.Helper()

	data, err := LoadData(dataPath)
	if err != nil {
		return nil, err
	}

	return RenderFile(writeRepoFile(t, appDir, ".conf", source, 0o644), data)
}

// Covers S3: top level keys of the data file are the template's fields, so a
// file holding `theme: dark` renders `{{.theme}}` as `dark`.
func TestLoadDataReadsTheKeysTemplatesUse(t *testing.T) {
	_, appDir := sandbox(t)
	path := writeDataFile(t, t.TempDir(), "theme: dark\neditor: nvim\n")

	got, err := renderWithDataFile(t, appDir, "theme = {{.theme}}\neditor = {{.editor}}\n", path)
	if err != nil {
		t.Fatalf("LoadData plus RenderFile returned error: %v", err)
	}
	if want := "theme = dark\neditor = nvim\n"; string(got) != want {
		t.Errorf("rendered content = %q, want %q", string(got), want)
	}
}

// Covers S4's data side: a store with no data file has no data at all.
func TestLoadDataWithoutAFileIsNilData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "template-data.yaml")

	data, err := LoadData(path)
	if err != nil {
		t.Fatalf("LoadData(missing file) returned error: %v", err)
	}
	if data != nil {
		t.Errorf("LoadData(missing file) = %#v, want nil data", data)
	}
}

// Covers S5: a data file with no entries is the same as no data file.
func TestLoadDataWithoutEntriesIsNilData(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "empty file", content: ""},
		{name: "blank lines", content: "\n\n"},
		{name: "comments only", content: "# nothing to say yet\n"},
		{name: "empty mapping", content: "{}\n"},
		{name: "empty block mapping", content: "---\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, err := LoadData(writeDataFile(t, t.TempDir(), tc.content))
			if err != nil {
				t.Fatalf("LoadData(%s) returned error: %v", tc.name, err)
			}
			if data != nil {
				t.Errorf("LoadData(%s) = %#v, want nil data", tc.name, data)
			}
		})
	}
}

// Covers S5: content that is not a YAML mapping fails and the error names the
// file the user has to edit.
func TestLoadDataRefusesContentThatIsNotAMapping(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
	}{
		{name: "sequence", content: "- theme\n- editor\n"},
		{name: "scalar", content: "just a string\n"},
		{name: "malformed", content: "theme: [unclosed\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeDataFile(t, t.TempDir(), tc.content)

			data, err := LoadData(path)
			if err == nil {
				t.Fatalf("LoadData(%s) = %#v, want an error", tc.name, data)
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("error = %q, want it to name %q", err, path)
			}
		})
	}
}

// Covers the unreadable side of S5: the failure names the path it could not
// read, so the user knows which file to fix.
func TestLoadDataRefusesAnUnreadableFile(t *testing.T) {
	t.Run("not a file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "template-data.yaml")
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatalf("creating a directory at the data file path: %v", err)
		}

		if _, err := LoadData(path); err == nil {
			t.Fatal("LoadData(directory) = nil, want an error")
		} else if !strings.Contains(err.Error(), path) {
			t.Errorf("error = %q, want it to name %q", err, path)
		} else if !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("error = %q, want it to refuse a path that is not a regular file before reading", err)
		}
	})

	t.Run("no read permission", func(t *testing.T) {
		if permissionBitsAreIgnored(t) {
			t.Skip("permission bits are ignored here, so nothing is unreadable")
		}

		path := writeDataFile(t, t.TempDir(), "theme: dark\n")
		if err := os.Chmod(path, 0o000); err != nil {
			t.Fatalf("removing read permission: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

		if _, err := LoadData(path); err == nil {
			t.Fatal("LoadData(unreadable file) = nil, want an error")
		} else if !strings.Contains(err.Error(), path) {
			t.Errorf("error = %q, want it to name %q", err, path)
		}
	})
}

// A data file that exists but cannot be read is a failure, not an absent file:
// a dangling symlink is exactly that, and reading it reports "not exist", which
// must not be mistaken for a store without data.
func TestLoadDataRefusesADanglingSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "template-data.yaml")
	if err := os.Symlink(filepath.Join(dir, "missing.yaml"), path); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	data, err := LoadData(path)

	if err == nil {
		t.Fatalf("LoadData(dangling symlink) = %v, nil, want an error naming the file", data)
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("error = %q, want it to name %q", err, path)
	}
}

// A symbolic link to a regular file is a legitimate way to keep the data beside
// the store, so following it stays allowed while the read is still gated on
// reading a regular file.
func TestLoadDataFollowsASymlinkToAFile(t *testing.T) {
	dir := t.TempDir()
	target := writeDataFile(t, dir, "theme: dark\n")
	path := filepath.Join(dir, "template-data.yaml")
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	data, err := LoadData(path)

	if err != nil {
		t.Fatalf("LoadData(symlink to a data file) returned error: %v", err)
	}
	mapping, ok := data.(map[string]any)
	if !ok {
		t.Fatalf("LoadData(symlink to a data file) = %T, want map[string]any", data)
	}
	if got := mapping["theme"]; got != "dark" {
		t.Errorf("theme = %v, want dark", got)
	}
}

// permissionBitsAreIgnored reports whether this process can reach a file whose
// permission bits are cleared, which is what root does and what Windows does with
// them. Asking the filesystem keeps the test build portable: os.Geteuid does not
// exist on Windows.
func permissionBitsAreIgnored(t *testing.T) bool {
	t.Helper()

	path := filepath.Join(t.TempDir(), "probe")
	if err := os.WriteFile(path, []byte("probe\n"), 0o600); err != nil {
		t.Fatalf("seeding the permission probe: %v", err)
	}
	if err := os.Chmod(path, 0o000); err != nil {
		return true
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

	_, err := os.ReadFile(path)

	return err == nil
}
