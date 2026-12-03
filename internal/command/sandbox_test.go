package command

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/wfrs-dev/got/internal/fs"
)

// sandbox points the home directory and the application directory at temporary
// paths so a test never reads or writes the real ones. It returns both, with the
// store already created the way a command creates it.
func sandbox(t *testing.T) (home, appDir string) {
	t.Helper()

	home, appDir = sandboxWithoutStore(t)
	if err := fs.EnsureStore(); err != nil {
		t.Fatalf("creating the sandbox store: %v", err)
	}

	return home, appDir
}

// sandboxWithoutStore resolves the same sandbox and leaves the store missing, so a
// test can observe the command that creates it.
func sandboxWithoutStore(t *testing.T) (home, appDir string) {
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
		t.Fatalf("sandbox app directory could not be resolved: %v", err)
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

// permissionBitsAreIgnored reports whether this process can reach a file whose
// permission bits are cleared, which is what root does and what Windows does with
// them. It asks the filesystem instead of the effective uid: os.Geteuid does not
// exist on Windows, and referring to it kept the whole test binary from compiling
// there.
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
