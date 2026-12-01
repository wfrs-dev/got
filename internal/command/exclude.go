package command

import (
	"bytes"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
)

// stateDirName is the directory inside the repository where got keeps its own
// state, such as the backup snapshots. BuildPlan skips it for the same reason it
// skips `.git`: it describes the tool, not a dotfile to deploy.
const stateDirName = ".got"

// excludeStateDir makes the repository ignore got's own state directory through
// its local exclude file, so the snapshots do not show up as untracked files and
// cannot be committed by accident.
//
// The local exclude file is the right place for this: a tracked `.gitignore`
// belongs to the repository's history, and got has no business editing it.
//
// A store that is not a git repository is left alone. So is a linked worktree or
// a submodule, whose `.git` is a file naming a directory somewhere else: this
// code cannot name that directory with confidence, and the backup matters more
// than the courtesy of an exclude rule.
func excludeStateDir(appDir string) error {
	info, err := os.Stat(filepath.Join(appDir, ".git"))
	if err != nil || !info.IsDir() {
		return nil
	}

	path := filepath.Join(appDir, ".git", "info", "exclude")

	content, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, iofs.ErrNotExist) {
		return fmt.Errorf("can't read `%s`: %w", path, err)
	}

	if hasExcludeRule(string(content), stateDirName) {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("can't create `%s`: %w", filepath.Dir(path), err)
	}

	rule := stateDirName + "/\n"
	// An exclude file whose last line has no newline would swallow the rule and
	// turn "*.swp" into "*.swp.got/".
	if len(content) > 0 && !bytes.HasSuffix(content, []byte("\n")) {
		rule = "\n" + rule
	}

	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("can't open `%s`: %w", path, err)
	}

	if _, err := file.WriteString(rule); err != nil {
		file.Close()
		return fmt.Errorf("can't write `%s`: %w", path, err)
	}

	if err := file.Close(); err != nil {
		return fmt.Errorf("can't write `%s`: %w", path, err)
	}

	return nil
}

// hasExcludeRule reports whether an exclude file already names the directory.
// Comments and the two spellings git accepts for a directory are both handled,
// so a rule the user wrote by hand is not duplicated.
func hasExcludeRule(content, name string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == name || line == name+"/" {
			return true
		}
	}

	return false
}
