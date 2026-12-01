package command

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wfrs-dev/got/internal/fs"
)

// sandbox points the home directory and the application directory at temporary
// paths so a test never reads or writes the real ones. It returns both.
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

// writeHomeFile creates a file at the given relative path under root, which the
// caller passes as either the sandbox home directory or the repository.
func writeHomeFile(t *testing.T, root, rel, content string) {
	t.Helper()

	abs := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		t.Fatalf("creating directory for %q: %v", rel, err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o644); err != nil {
		t.Fatalf("writing file %q: %v", rel, err)
	}
}
