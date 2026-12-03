package fs

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// sandbox holds the temporary directories a test points the environment at, so
// nothing here ever reads or writes the real home directory.
type sandbox struct {
	root         string
	home         string
	data         string
	localAppData string
}

// isolate points every environment variable the package reads at a fresh
// temporary directory. The caller receives the paths it must resolve to.
func isolate(t *testing.T) sandbox {
	t.Helper()

	root := t.TempDir()
	env := sandbox{
		root:         root,
		home:         filepath.Join(root, "home"),
		data:         filepath.Join(root, "data"),
		localAppData: filepath.Join(root, "localappdata"),
	}

	for _, dir := range []string{env.home, env.data, env.localAppData} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("creating sandbox directory %q: %v", dir, err)
		}
	}

	// HOME is what this package reads on darwin and linux; USERPROFILE is what
	// Windows resolves it from, so both point at the sandbox and no test can fall
	// back to the real profile.
	t.Setenv("HOME", env.home)
	t.Setenv("USERPROFILE", env.home)
	t.Setenv("XDG_DATA_HOME", env.data)
	t.Setenv("LOCALAPPDATA", env.localAppData)

	return env
}

// UserHomeDir answers with the home directory the environment names.
func TestUserHomeDirResolvesTheHomeEnvironment(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.UserHomeDir reads USERPROFILE on windows, so HOME is only its fallback")
	}

	env := isolate(t)

	got, err := UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir() returned error: %v", err)
	}
	if got != env.home {
		t.Errorf("UserHomeDir() = %q, want the sandbox home %q", got, env.home)
	}
}

// S2: an unresolvable home names the variable the platform reads, and the OS
// error that came with it.
func TestUserHomeDirNamesTheMissingVariable(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	got, err := UserHomeDir()
	if err == nil {
		t.Fatalf("UserHomeDir() = %q, want an error when the home is not set", got)
	}
	if got != "" {
		t.Errorf("UserHomeDir() = %q alongside an error, want an empty path", got)
	}

	want := "HOME"
	if runtime.GOOS == "windows" {
		want = "USERPROFILE"
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("UserHomeDir() error = %q, want it to name `%s`", err, want)
	}
	if !strings.Contains(err.Error(), "not defined") {
		t.Errorf("UserHomeDir() error = %q, want it to carry the OS error", err)
	}
}

// UserAppDir lives in the platform's own data root, as a `got` directory below
// it, and resolving it creates nothing (S1).
func TestUserAppDirResolvesThePlatformBaseWithoutCreatingIt(t *testing.T) {
	env := isolate(t)

	var want string
	switch runtime.GOOS {
	case "windows":
		want = filepath.Join(env.localAppData, "got")
	case "darwin":
		want = filepath.Join(env.home, "Library", "Application Support", "got")
	default:
		want = filepath.Join(env.data, "got")
	}

	got, err := UserAppDir()
	if err != nil {
		t.Fatalf("UserAppDir() returned error: %v", err)
	}
	if got != want {
		t.Fatalf("UserAppDir() = %q, want %q on %s", got, want, runtime.GOOS)
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Errorf("UserAppDir() created `%s`; resolving a path must not write to disk", got)
	}
}

// Without XDG_DATA_HOME, a non-windows, non-darwin system falls back under the home directory.
func TestUserAppDirFallsBackToTheHomeDataShare(t *testing.T) {
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		t.Skip("this fallback only exists on the platforms that read XDG_DATA_HOME")
	}

	env := isolate(t)
	t.Setenv("XDG_DATA_HOME", "")

	want := filepath.Join(env.home, ".local", "share", "got")
	got, err := UserAppDir()
	if err != nil {
		t.Fatalf("UserAppDir() without XDG_DATA_HOME returned error: %v", err)
	}
	if got != want {
		t.Errorf("UserAppDir() without XDG_DATA_HOME = %q, want %q", got, want)
	}
}

// S2: a base the platform cannot name is reported with the variable it looked at.
func TestUserAppDirNamesTheMissingVariable(t *testing.T) {
	isolate(t)

	var want string
	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", "")
		want = "LOCALAPPDATA"
	case "darwin":
		t.Setenv("HOME", "")
		want = "HOME"
	default:
		t.Setenv("XDG_DATA_HOME", "")
		t.Setenv("HOME", "")
		want = "XDG_DATA_HOME"
	}

	got, err := UserAppDir()
	if err == nil {
		t.Fatalf("UserAppDir() = %q, want an error when the base is not set", got)
	}
	if got != "" {
		t.Errorf("UserAppDir() = %q alongside an error, want an empty path", got)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("UserAppDir() error = %q, want it to name `%s`", err, want)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" && !strings.Contains(err.Error(), "HOME") {
		t.Errorf("UserAppDir() error = %q, want it to name the `HOME` fallback it looked at too", err)
	}
}

// S3: the store is created by an explicit step, with today's mode, and asking
// twice is not a failure.
func TestEnsureStoreCreatesTheStoreDirectory(t *testing.T) {
	isolate(t)

	dir, err := UserAppDir()
	if err != nil {
		t.Fatalf("UserAppDir() returned error: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("`%s` exists before EnsureStore; the getter must not create it", dir)
	}

	if err := EnsureStore(); err != nil {
		t.Fatalf("EnsureStore() returned error: %v", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("EnsureStore() did not create `%s`: %v", dir, err)
	}
	if !info.IsDir() {
		t.Errorf("EnsureStore() created %q, want a directory", dir)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o755 {
		t.Errorf("store mode = %v, want 0755", info.Mode().Perm())
	}

	if err := EnsureStore(); err != nil {
		t.Errorf("EnsureStore() on an existing store returned error: %v", err)
	}
}

// S3: a store that cannot be created is reported with the directory and the OS
// error, while the getter alone still answers with the path it cannot create.
func TestEnsureStoreReportsTheDirectoryItCannotCreate(t *testing.T) {
	env := isolate(t)

	blocker := filepath.Join(env.root, "blocker")
	if err := os.WriteFile(blocker, []byte("not a directory\n"), 0o644); err != nil {
		t.Fatalf("seeding blocker file: %v", err)
	}

	switch runtime.GOOS {
	case "windows":
		t.Setenv("LOCALAPPDATA", blocker)
	case "darwin":
		t.Setenv("HOME", blocker)
	default:
		t.Setenv("XDG_DATA_HOME", blocker)
	}

	dir, err := UserAppDir()
	if err != nil {
		t.Fatalf("UserAppDir() = %v, want the path it cannot create", err)
	}

	err = EnsureStore()
	if err == nil {
		t.Fatalf("EnsureStore() under a file = nil, want an error")
	}
	if !strings.Contains(err.Error(), dir) {
		t.Errorf("EnsureStore() error = %q, want it to name `%s`", err, dir)
	}
	if errors.Unwrap(err) == nil {
		t.Errorf("EnsureStore() error = %q, want it to wrap the OS error", err)
	}
}

// Exists answers presence, absence, and the directory-only variant.
func TestExistsReportsPresenceAndAbsence(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("content\n"), 0o644); err != nil {
		t.Fatalf("seeding file: %v", err)
	}

	cases := []struct {
		name     string
		path     string
		checkDir bool
		want     bool
	}{
		{name: "present file", path: file, want: true},
		{name: "file asked as a directory", path: file, checkDir: true, want: false},
		{name: "present directory", path: dir, checkDir: true, want: true},
		{name: "missing path", path: filepath.Join(dir, "missing"), want: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Exists(tc.path, tc.checkDir)
			if err != nil {
				t.Fatalf("Exists(%q, %v) returned error: %v", tc.path, tc.checkDir, err)
			}
			if got != tc.want {
				t.Errorf("Exists(%q, %v) = %v, want %v", tc.path, tc.checkDir, got, tc.want)
			}
		})
	}
}

// A stat failure that is not an absence is reported as an error, not as "missing".
func TestExistsReportsAStatFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows does not deny access through directory permissions")
	}
	if permissionBitsAreIgnored(t) {
		t.Skip("permission bits are ignored here, so the lock has no effect")
	}

	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatalf("creating locked directory: %v", err)
	}

	inside := filepath.Join(locked, "file.txt")
	if err := os.WriteFile(inside, []byte("content\n"), 0o644); err != nil {
		t.Fatalf("seeding inside the locked directory: %v", err)
	}

	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatalf("locking the directory: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	got, err := Exists(inside)
	if err == nil {
		t.Fatalf("Exists() inside an unreadable directory = %v, want an error", got)
	}
	if got {
		t.Errorf("Exists() inside an unreadable directory = true, want false")
	}
}

// Copy carries a file's bytes and its permission bits to the destination.
func TestCopyCopiesFileContentAndMode(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	content := "line one\nline two\n"
	if err := os.WriteFile(src, []byte(content), 0o640); err != nil {
		t.Fatalf("seeding source file: %v", err)
	}
	if err := os.Chmod(src, 0o640); err != nil {
		t.Fatalf("setting source mode: %v", err)
	}

	dst := filepath.Join(dir, "nested", "dst.txt")
	if err := Copy(src, dst); err != nil {
		t.Fatalf("Copy() returned error: %v", err)
	}

	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("reading the copy: %v", err)
	}
	if string(got) != content {
		t.Errorf("copied content = %q, want %q", string(got), content)
	}

	info, err := os.Stat(dst)
	if err != nil {
		t.Fatalf("stating the copy: %v", err)
	}
	// Windows keeps only a read-only bit, so it reports 0666 whatever the source
	// mode was; there the mode is not an observable of a copy.
	if want := os.FileMode(0o640); runtime.GOOS != "windows" && info.Mode().Perm() != want {
		t.Errorf("copied file mode = %v, want %v", info.Mode().Perm(), want)
	}
}

// Copy carries a whole tree, keeping each entry's bytes and mode.
func TestCopyCopiesDirectoryTree(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatalf("creating source tree: %v", err)
	}

	files := map[string]struct {
		content string
		mode    os.FileMode
	}{
		"top.txt":     {content: "top\n", mode: 0o644},
		"sub/inner":   {content: "inner\n", mode: 0o600},
		"sub/another": {content: "", mode: 0o644},
	}
	for rel, file := range files {
		abs := filepath.Join(src, rel)
		if err := os.WriteFile(abs, []byte(file.content), file.mode); err != nil {
			t.Fatalf("seeding %q: %v", rel, err)
		}
		if err := os.Chmod(abs, file.mode); err != nil {
			t.Fatalf("setting mode of %q: %v", rel, err)
		}
	}

	dst := filepath.Join(dir, "dst")
	if err := Copy(src, dst); err != nil {
		t.Fatalf("Copy() returned error: %v", err)
	}

	for rel, file := range files {
		abs := filepath.Join(dst, rel)
		got, err := os.ReadFile(abs)
		if err != nil {
			t.Fatalf("reading copy of %q: %v", rel, err)
		}
		if string(got) != file.content {
			t.Errorf("copied content of %q = %q, want %q", rel, string(got), file.content)
		}

		info, err := os.Stat(abs)
		if err != nil {
			t.Fatalf("stating copy of %q: %v", rel, err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != file.mode {
			t.Errorf("copied mode of %q = %v, want %v", rel, info.Mode().Perm(), file.mode)
		}
	}
}

// Touch creates a missing file and, on an existing one, only moves its timestamps.
func TestTouchCreatesThenUpdatesModTime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "touched")

	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the path exists before the test: %v", err)
	}

	if err := Touch(path); err != nil {
		t.Fatalf("Touch() on a missing file returned error: %v", err)
	}

	created, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Touch() did not create the file: %v", err)
	}
	if created.Size() != 0 {
		t.Errorf("created file size = %d, want an empty file", created.Size())
	}

	content := "kept\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing content to touch: %v", err)
	}

	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatalf("setting an old timestamp: %v", err)
	}

	if err := Touch(path); err != nil {
		t.Fatalf("Touch() on an existing file returned error: %v", err)
	}

	updated, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stating the touched file: %v", err)
	}
	if !updated.ModTime().After(old) {
		t.Errorf("modification time = %v, want it updated past %v", updated.ModTime(), old)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading the touched file: %v", err)
	}
	if string(got) != content {
		t.Errorf("touched content = %q, want it unchanged as %q", string(got), content)
	}
}

// PrettyPath keeps paths inside the home directory short and leaves the rest alone.
func TestPrettyPathShortensOnlyPathsInsideHome(t *testing.T) {
	env := isolate(t)

	inside := filepath.Join(env.home, ".config", "nvim", "init.lua")
	if got, want := PrettyPath(inside), "~/.config/nvim/init.lua"; got != want {
		t.Errorf("PrettyPath(%q) = %q, want %q", inside, got, want)
	}

	outside := filepath.Join(env.root, "elsewhere", "file")
	if got := PrettyPath(outside); got != outside {
		t.Errorf("PrettyPath(%q) = %q, want it unchanged", outside, got)
	}

	if got := PrettyPath(env.home); got != "~" {
		t.Errorf("PrettyPath(home) = %q, want %q", got, "~")
	}
}

// An unresolvable home is not a failure to shorten a path: the caller only
// wanted a shorter line, so the path comes back as it went in.
func TestPrettyPathLeavesThePathWhenTheHomeCannotBeResolved(t *testing.T) {
	isolate(t)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")

	path := filepath.Join(t.TempDir(), "elsewhere", "file")
	if got := PrettyPath(path); got != path {
		t.Errorf("PrettyPath(%q) with no home = %q, want it unchanged", path, got)
	}
}

// The editor is chosen from the environment before the platform default, which is
// the one thing a caller can rely on without a terminal in the way.
func TestEditorNamePrefersEditorThenVisualThenTheDefault(t *testing.T) {
	for _, tc := range []struct {
		name    string
		editor  string
		visual  string
		want    string
		comment string
	}{
		{name: "editor wins", editor: "nvim", visual: "nano", want: "nvim"},
		{name: "visual when editor is unset", visual: "nano", want: "nano"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("EDITOR", tc.editor)
			t.Setenv("VISUAL", tc.visual)

			if got := EditorName(); got != tc.want {
				t.Errorf("EditorName() = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("platform default", func(t *testing.T) {
		t.Setenv("EDITOR", "")
		t.Setenv("VISUAL", "")

		want := "vi"
		if runtime.GOOS == "windows" {
			want = "notepad"
		}
		if got := EditorName(); got != want {
			t.Errorf("EditorName() = %q, want %q", got, want)
		}
	})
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
