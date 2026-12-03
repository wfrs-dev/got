package paths

import (
	"errors"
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
		t.Fatalf("sandbox app directory could not be resolved: %v", err)
	}
	// The store is created by the command that writes to it, so a test that
	// resolves inside it asks for it explicitly, exactly as a command does.
	if err := fs.EnsureStore(); err != nil {
		t.Fatalf("creating the sandbox store: %v", err)
	}

	return home, appDir
}

func TestCleanAcceptsRepositoryRelativePaths(t *testing.T) {
	home, _ := sandbox(t)

	for _, rel := range []string{".gitconfig", ".config/nvim/init.lua", "./.zshrc", ".config/../.zshrc"} {
		got, err := Clean(rel)
		if err != nil {
			t.Errorf("Clean(%q) returned error: %v", rel, err)
			continue
		}
		if filepath.IsAbs(got) {
			t.Errorf("Clean(%q) = %q, want a relative path", rel, got)
		}
		if _, err := os.Stat(filepath.Join(home, got)); err != nil && !os.IsNotExist(err) {
			t.Errorf("Clean(%q) = %q, which does not resolve inside the home directory", rel, got)
		}
	}
}

func TestCleanAcceptsAbsolutePathsInsideHome(t *testing.T) {
	home, _ := sandbox(t)

	got, err := Clean(filepath.Join(home, ".config"))
	if err != nil {
		t.Fatalf("Clean(absolute path inside home) returned error: %v", err)
	}
	if want := ".config"; got != want {
		t.Errorf("Clean(absolute path inside home) = %q, want %q", got, want)
	}
}

func TestCleanExpandsTilde(t *testing.T) {
	_, _ = sandbox(t)

	got, err := Clean("~/.gitconfig")
	if err != nil {
		t.Fatalf("Clean(tilde path) returned error: %v", err)
	}
	if want := ".gitconfig"; got != want {
		t.Errorf("Clean(tilde path) = %q, want %q", got, want)
	}
}

// Covers the R2-001 over-reach: only "~" alone or "~" followed by a separator
// is a home prefix, so an entry literally named "~foo" keeps its name.
func TestCleanKeepsLiteralTildeName(t *testing.T) {
	sandbox(t)

	got, err := Clean("~foo/.bashrc")
	if err != nil {
		t.Fatalf("Clean(literal tilde path) returned error: %v", err)
	}
	if want := filepath.Join("~foo", ".bashrc"); got != want {
		t.Errorf("Clean(literal tilde path) = %q, want %q", got, want)
	}
}

func TestCleanRejectsPathsOutsideHome(t *testing.T) {
	sandbox(t)

	for _, rel := range []string{
		"../etc/passwd",
		".config/../../outside",
		"/etc/passwd",
		string(filepath.Separator) + filepath.Join("tmp", "escape"),
	} {
		if got, err := Clean(rel); !errors.Is(err, ErrOutsideHome) {
			t.Errorf("Clean(%q) = (%q, %v), want ErrOutsideHome", rel, got, err)
		}
	}
}

func TestCleanRejectsEmptyAndRoot(t *testing.T) {
	sandbox(t)

	for _, rel := range []string{"", "   ", "~", "."} {
		if got, err := Clean(rel); !errors.Is(err, ErrEmpty) {
			t.Errorf("Clean(%q) = (%q, %v), want ErrEmpty", rel, got, err)
		}
	}
}

func TestResolveMirrorsHomeIntoRepository(t *testing.T) {
	home, appDir := sandbox(t)

	src, dst, err := Resolve(".gitconfig")
	if err != nil {
		t.Fatalf("Resolve(.gitconfig) returned error: %v", err)
	}

	if want := filepath.Join(appDir, ".gitconfig"); src != want {
		t.Errorf("Resolve source = %q, want %q", src, want)
	}
	if want := filepath.Join(home, ".gitconfig"); dst != want {
		t.Errorf("Resolve destination = %q, want %q", dst, want)
	}

	src, dst, err = Resolve(".config/nvim/init.lua")
	if err != nil {
		t.Fatalf("Resolve(nested path) returned error: %v", err)
	}
	if want := filepath.Join(appDir, ".config", "nvim", "init.lua"); src != want {
		t.Errorf("Resolve nested source = %q, want %q", src, want)
	}
	if want := filepath.Join(home, ".config", "nvim", "init.lua"); dst != want {
		t.Errorf("Resolve nested destination = %q, want %q", dst, want)
	}
}

func TestResolveRejectsEscapeAttempt(t *testing.T) {
	sandbox(t)

	if repoPath, homePath, err := Resolve("../../.ssh/id_rsa"); !errors.Is(err, ErrNotRelative) {
		t.Errorf("Resolve(escape) = (%q, %q, %v), want ErrNotRelative", repoPath, homePath, err)
	}
}

func TestResolveRejectsAbsolutePath(t *testing.T) {
	home, _ := sandbox(t)

	// Resolve takes a path that is already relative to the home directory. An
	// absolute path is either a caller bug or user input that has not been
	// cleaned yet, and re-interpreting it would silently double the path when the
	// repository lives inside the home directory.
	if repoPath, homePath, err := Resolve(filepath.Join(home, ".gitconfig")); !errors.Is(err, ErrNotRelative) {
		t.Errorf("Resolve(absolute) = (%q, %q, %v), want ErrNotRelative", repoPath, homePath, err)
	}
}

// Covers the default layout, where the repository lives inside the home
// directory: an absolute repository path must still be rejected instead of being
// re-read as a path relative to the home directory.
func TestResolveRejectsAbsoluteRepositoryPathInsideHome(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("creating sandbox home: %v", err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")

	appDir, err := fs.UserAppDir()
	if err != nil {
		t.Fatalf("app directory could not be resolved: %v", err)
	}

	if repoPath, homePath, err := Resolve(filepath.Join(appDir, ".gitconfig")); !errors.Is(err, ErrNotRelative) {
		t.Errorf("Resolve(absolute repository path inside home) = (%q, %q, %v), want ErrNotRelative", repoPath, homePath, err)
	}
}

func TestResolveInputAcceptsWhatTheUserTypes(t *testing.T) {
	home, appDir := sandbox(t)

	for _, input := range []string{".gitconfig", "~/.gitconfig", filepath.Join(home, ".gitconfig")} {
		repoPath, homePath, err := ResolveInput(input)
		if err != nil {
			t.Errorf("ResolveInput(%q) returned error: %v", input, err)
			continue
		}
		if want := filepath.Join(appDir, ".gitconfig"); repoPath != want {
			t.Errorf("ResolveInput(%q) repo path = %q, want %q", input, repoPath, want)
		}
		if want := filepath.Join(home, ".gitconfig"); homePath != want {
			t.Errorf("ResolveInput(%q) home path = %q, want %q", input, homePath, want)
		}
	}
}

func TestFromAbsRoundTripsResolve(t *testing.T) {
	_, appDir := sandbox(t)

	src, _, err := Resolve(".config/nvim/init.lua")
	if err != nil {
		t.Fatalf("Resolve returned error: %v", err)
	}

	rel, err := FromAbs(appDir, src)
	if err != nil {
		t.Fatalf("FromAbs(%q) returned error: %v", src, err)
	}
	if want := filepath.Join(".config", "nvim", "init.lua"); rel != want {
		t.Errorf("FromAbs = %q, want %q", rel, want)
	}
}

func TestFromAbsRejectsPathOutsideRepository(t *testing.T) {
	_, appDir := sandbox(t)

	if rel, err := FromAbs(appDir, filepath.Join(filepath.Dir(appDir), "outside")); !errors.Is(err, ErrOutsideRepository) {
		t.Errorf("FromAbs(path outside repository) = (%q, %v), want ErrOutsideRepository", rel, err)
	}
}

// Covers the over-reach gap: an entry whose name starts with "~" must stay a
// literal file name, because FromAbs is not user input.
func TestFromAbsKeepsLiteralTildeName(t *testing.T) {
	home, appDir := sandbox(t)

	rel, err := FromAbs(appDir, filepath.Join(appDir, "~foo", "x"))
	if err != nil {
		t.Fatalf("FromAbs(~foo/x) returned error: %v", err)
	}
	if want := filepath.Join("~foo", "x"); rel != want {
		t.Fatalf("FromAbs = %q, want the literal %q", rel, want)
	}

	repoPath, homePath, err := Resolve(rel)
	if err != nil {
		t.Fatalf("Resolve(%q) returned error: %v", rel, err)
	}
	if want := filepath.Join(appDir, "~foo", "x"); repoPath != want {
		t.Errorf("repo path = %q, want %q", repoPath, want)
	}
	if want := filepath.Join(home, "~foo", "x"); homePath != want {
		t.Errorf("home path = %q, want %q", homePath, want)
	}
}

func TestResolveRejectsRepositoryParentSymlinkOutside(t *testing.T) {
	_, appDir := sandbox(t)
	outside := t.TempDir()

	if err := os.Symlink(outside, filepath.Join(appDir, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if repoPath, homePath, err := Resolve(".config/newfile"); !errors.Is(err, ErrSymlinkEscape) {
		t.Errorf("Resolve(symlinked repository parent) = (%q, %q, %v), want ErrSymlinkEscape", repoPath, homePath, err)
	}
}

func TestResolveRejectsHomeParentSymlinkOutside(t *testing.T) {
	home, _ := sandbox(t)
	outside := t.TempDir()

	if err := os.Symlink(outside, filepath.Join(home, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if repoPath, homePath, err := Resolve(".config/newfile"); !errors.Is(err, ErrSymlinkEscape) {
		t.Errorf("Resolve(symlinked home parent) = (%q, %q, %v), want ErrSymlinkEscape", repoPath, homePath, err)
	}
}

func TestResolveAllowsSymlinkThatStaysInside(t *testing.T) {
	home, _ := sandbox(t)

	// A repository linked into place is a normal dotfiles setup, so a link that
	// resolves back inside the tree must keep working.
	target := filepath.Join(home, "dotfiles", "config")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatalf("creating link target: %v", err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	_, homePath, err := Resolve(".config/nvim/init.lua")
	if err != nil {
		t.Fatalf("Resolve(symlink staying inside) returned error: %v", err)
	}
	if want := filepath.Join(home, ".config", "nvim", "init.lua"); homePath != want {
		t.Errorf("home path = %q, want the logical %q", homePath, want)
	}
}

// Covers the R4-001 regression: a command that only touches the repository side
// must resolve it without validating the home mirror.
func TestResolveRepoInputSkipsHomeContainment(t *testing.T) {
	home, appDir := sandbox(t)
	outside := t.TempDir()

	if err := os.Symlink(outside, filepath.Join(home, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	if _, _, err := ResolveInput(".config/newfile"); !errors.Is(err, ErrSymlinkEscape) {
		t.Fatalf("ResolveInput(symlinked home parent) = %v, want ErrSymlinkEscape", err)
	}

	repoPath, err := ResolveRepoInput(".config/newfile")
	if err != nil {
		t.Fatalf("ResolveRepoInput(symlinked home parent) returned error: %v", err)
	}
	if want := filepath.Join(appDir, ".config", "newfile"); repoPath != want {
		t.Errorf("repository path = %q, want %q", repoPath, want)
	}
}

// Covers the R1-002 guard: the repository's own .git is metadata, while a
// nested .git directory elsewhere still mirrors a home file.
func TestIsRepoMetadata(t *testing.T) {
	_, appDir := sandbox(t)

	cases := map[string]bool{
		".git":                           true,
		filepath.Join(".git", "config"):  true,
		filepath.Join(".config", ".git"): false,
		filepath.Join("gitconfig"):       false,
	}

	for rel, want := range cases {
		if got := IsRepoMetadata(filepath.Join(appDir, rel)); got != want {
			t.Errorf("IsRepoMetadata(%q) = %v, want %v", rel, got, want)
		}
	}
}

// unresolvable points every variable the home and the store are read from at
// nothing, so resolution has no root to build on.
func unresolvable(t *testing.T) {
	t.Helper()

	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("LOCALAPPDATA", "")
}

// S4: a resolution that has nothing to resolve against reports the failure
// instead of joining an empty root, and the message names what to set.
func TestResolutionReportsAnUnresolvableEnvironment(t *testing.T) {
	unresolvable(t)

	homeVariable := "HOME"
	storeVariable := "XDG_DATA_HOME"
	switch runtime.GOOS {
	case "windows":
		homeVariable = "USERPROFILE"
		storeVariable = "LOCALAPPDATA"
	case "darwin":
		storeVariable = "HOME"
	}

	cases := []struct {
		name string
		call func() error
		want string
	}{
		{name: "Clean", want: homeVariable, call: func() error {
			_, err := Clean("~/.gitconfig")
			return err
		}},
		{name: "ResolveHome", want: homeVariable, call: func() error {
			_, err := ResolveHome(".gitconfig")
			return err
		}},
		{name: "Resolve", want: storeVariable, call: func() error {
			_, _, err := Resolve(".gitconfig")
			return err
		}},
		{name: "ResolveRepo", want: storeVariable, call: func() error {
			_, err := ResolveRepo(".gitconfig")
			return err
		}},
		{name: "ResolveInput", want: homeVariable, call: func() error {
			_, _, err := ResolveInput(".gitconfig")
			return err
		}},
		{name: "ResolveRepoInput", want: homeVariable, call: func() error {
			_, err := ResolveRepoInput(".gitconfig")
			return err
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call()
			if err == nil {
				t.Fatalf("%s() resolved against an unresolvable environment, want an error", tc.name)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%s() error = %q, want it to name `%s`", tc.name, err, tc.want)
			}
		})
	}
}

// S5: a symlink escape names the path inside the tree the user can act on, not
// only the absolute paths involved.
func TestResolveNamesTheRelativePathInASymlinkEscape(t *testing.T) {
	_, appDir := sandbox(t)
	outside := t.TempDir()

	if err := os.Symlink(outside, filepath.Join(appDir, ".config")); err != nil {
		t.Skipf("symlinks are not available: %v", err)
	}

	rel := filepath.Join(".config", "newfile")
	_, _, err := Resolve(rel)
	if !errors.Is(err, ErrSymlinkEscape) {
		t.Fatalf("Resolve(%q) = %v, want ErrSymlinkEscape", rel, err)
	}

	message := err.Error()
	if !strings.Contains(message, "`"+rel+"`") {
		t.Errorf("error = %q, want it to name `%s`", message, rel)
	}
	if strings.Contains(message, appDir) {
		t.Errorf("error = %q, want it to omit the absolute repository path", message)
	}
}
