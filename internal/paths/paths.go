// Package paths resolves the repository-relative paths used by got.
//
// The dotfiles repository mirrors the home directory: a file stored at
// <app dir>/.gitconfig is applied to $HOME/.gitconfig, and a file stored at
// <app dir>/.config/nvim/init.lua is applied to $HOME/.config/nvim/init.lua.
// Because the mirror is positional, every command resolves both sides here so
// the mapping stays identical everywhere and user input can never escape the
// home directory.
package paths

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wfrs-dev/got/internal/fs"
)

// ErrEmpty is returned when the user supplied no path, or the home directory
// itself.
var ErrEmpty = errors.New("path cannot be empty")

// ErrOutsideHome is returned when a user supplied path does not stay inside the
// home directory.
var ErrOutsideHome = errors.New("path must stay inside the home directory")

// ErrOutsideRepository is returned when a path does not belong to the
// repository.
var ErrOutsideRepository = errors.New("path must stay inside the dotfiles repository")

// ErrNotRelative is returned when a path that must be relative to the home
// directory is absolute, or is the home directory itself.
var ErrNotRelative = errors.New("path must be relative to the home directory")

// ErrSymlinkEscape is returned when a path resolves, through a symbolic link,
// outside the tree it belongs to.
var ErrSymlinkEscape = errors.New("path resolves outside its tree through a symbolic link")

// Clean normalizes a path typed by the user into a path relative to the home
// directory. It accepts a bare relative path (".gitconfig",
// ".config/nvim/init.lua"), a path prefixed with "~", or an absolute path inside
// the home directory. Anything that resolves outside the home directory is
// rejected with ErrOutsideHome.
//
// Clean is only for user input. A path that is already relative to the home
// directory must go through Resolve directly, because Clean would re-interpret
// an absolute repository path as if it were a user supplied one.
func Clean(input string) (string, error) {
	input = strings.TrimSpace(input)
	input = strings.TrimSuffix(input, string(filepath.Separator))

	if input == "" {
		return "", ErrEmpty
	}

	home := fs.UserHomeDir()
	if home == "" {
		return "", errors.New("home directory not found")
	}

	switch {
	case input == "~":
		return "", ErrEmpty
	case strings.HasPrefix(input, "~"):
		// "~/x" and "~\x" both mean "x relative to the home directory".
		input = filepath.Join(home, strings.TrimLeft(input[1:], `/\`))
	}

	if filepath.IsAbs(input) {
		inside, err := filepath.Rel(home, input)
		if err != nil {
			return "", fmt.Errorf("%w: `%s`", ErrOutsideHome, input)
		}
		input = inside
	}

	rel := filepath.Clean(input)
	if rel == "." {
		return "", ErrEmpty
	}
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%w: `%s`", ErrOutsideHome, rel)
	}

	return rel, nil
}

// Resolve maps a path already relative to the home directory to the pair
// (repository path, home path). Both sides always land at the same relative
// position, which is what keeps the repository a mirror of the home directory.
//
// The names are part of the contract: callers must pick the side matching the
// direction they move data, because some commands read the repository and write
// the home directory while others do the opposite.
func Resolve(rel string) (repoPath, homePath string, err error) {
	if filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("%w: `%s` is absolute, use Clean for user input", ErrNotRelative, rel)
	}

	rel = filepath.Clean(rel)
	if rel == "." || !filepath.IsLocal(rel) {
		return "", "", fmt.Errorf("%w: `%s`", ErrNotRelative, rel)
	}

	home := fs.UserHomeDir()
	if home == "" {
		return "", "", errors.New("home directory not found")
	}

	appDir := fs.UserAppDir()
	if appDir == "" {
		return "", "", errors.New("app directory not found")
	}

	repoPath = filepath.Join(appDir, rel)
	homePath = filepath.Join(home, rel)

	if err := withinRealRoot(appDir, repoPath); err != nil {
		return "", "", err
	}
	if err := withinRealRoot(home, homePath); err != nil {
		return "", "", err
	}

	return repoPath, homePath, nil
}

// withinRealRoot reports whether path stays inside root once symbolic links are
// resolved. Only the deepest existing ancestor is resolved, because the path
// itself usually does not exist yet.
//
// A symbolic link inside the tree is allowed as long as it resolves back inside
// it, which keeps a repository linked into place working while still refusing a
// link that points somewhere else.
func withinRealRoot(root, path string) error {
	rootReal, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("can't resolve `%s`: %w", root, err)
	}

	existing := path
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}

		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}

	existingReal, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return fmt.Errorf("can't resolve `%s`: %w", existing, err)
	}

	rel, err := filepath.Rel(rootReal, existingReal)
	if err != nil {
		return fmt.Errorf("%w: `%s`", ErrSymlinkEscape, path)
	}
	if rel != "." && !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: `%s` resolves to `%s`", ErrSymlinkEscape, path, existingReal)
	}

	return nil
}

// ResolveInput accepts what a user types on the command line: it cleans the
// input and then resolves it. Commands should prefer this over Resolve.
func ResolveInput(input string) (repoPath, homePath string, err error) {
	rel, err := Clean(input)
	if err != nil {
		return "", "", err
	}

	return Resolve(rel)
}

// FromAbs converts an absolute repository path into the path Resolve expects, so
// callers walking the repository can reuse the same mapping. It rejects paths
// outside the repository.
func FromAbs(appDir, abs string) (string, error) {
	rel, err := filepath.Rel(appDir, abs)
	if err != nil {
		return "", fmt.Errorf("%w: `%s`", ErrOutsideRepository, abs)
	}

	rel = filepath.Clean(rel)
	if rel == "." || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("%w: `%s`", ErrOutsideRepository, abs)
	}

	return rel, nil
}
