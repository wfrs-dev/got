package command

import (
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
)

// stateDirName is the directory inside the repository where got keeps its own
// state, such as the backup snapshots. buildPlan skips it for the same reason it
// skips `.git`: it describes the tool, not a dotfile to deploy.
const stateDirName = ".got"

// snapshotDirName is the part of the state directory got writes into: one
// directory per backup snapshot. It is the only thing kept out of the store's
// git, so the data file beside it stays visible and the user can commit it.
const snapshotDirName = "backups"

// snapshotRule is the exclude pattern without its trailing slash, which is the
// spelling hasExcludeRule takes.
const snapshotRule = stateDirName + "/" + snapshotDirName

// excludeRule is the line got adds to the repository's local exclude file. It
// names the snapshot directory alone instead of the whole state directory:
// `.got/template-data.yaml` is a file the user keeps and versions with the
// store, and ignoring `.got/` made `git add` refuse it.
const excludeRule = snapshotRule + "/"

// excludeStateDir makes the repository ignore got's backup snapshots through
// its local exclude file, so they do not show up as untracked files and cannot
// be committed by accident.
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

	text := string(content)

	// The store already ignores the snapshots and no longer ignores the whole
	// state directory, so there is nothing to add and nothing to replace.
	if hasExcludeRule(text, snapshotRule) && !hasExcludeRule(text, stateDirName) {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("can't create `%s`: %w", filepath.Dir(path), err)
	}

	// A store that still holds the old rule is rewritten: appending the narrow
	// one would leave the data file hidden and give the store two rules that
	// disagree about `.got`.
	if hasExcludeRule(text, stateDirName) {
		return replaceExcludeRule(path, text)
	}

	return appendExcludeRule(path, text)
}

// appendExcludeRule adds the snapshot rule to an exclude file that does not name
// it yet, leaving every existing line untouched.
func appendExcludeRule(path, content string) error {
	rule := excludeRule + "\n"
	// An exclude file whose last line has no newline would swallow the rule and
	// turn "*.swp" into "*.swp.got/backups/".
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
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

// replaceExcludeRule rewrites an exclude file that still ignores the whole state
// directory, narrowing that rule to the snapshot directory and leaving every
// other line where it is. If the narrow rule is already there as well, the two
// are collapsed into one instead of accumulating.
func replaceExcludeRule(path, content string) error {
	lines := strings.Split(content, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}

	out := make([]string, 0, len(lines))
	written := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if namesExcludeRule(trimmed, stateDirName) || namesExcludeRule(trimmed, snapshotRule) {
			if !written {
				out = append(out, excludeRule)
				written = true
			}
			continue
		}

		out = append(out, line)
	}
	if !written {
		out = append(out, excludeRule)
	}

	if err := os.WriteFile(path, []byte(strings.Join(out, "\n")+"\n"), 0o644); err != nil {
		return fmt.Errorf("can't write `%s`: %w", path, err)
	}

	return nil
}

// hasExcludeRule reports whether an exclude file already names the directory.
// Comments and every spelling git accepts for a directory are both handled, so a
// rule the user wrote by hand is not duplicated.
func hasExcludeRule(content, name string) bool {
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if namesExcludeRule(line, name) {
			return true
		}
	}

	return false
}

// namesExcludeRule reports whether a single exclude line names the directory.
// git accepts a directory rule with or without its trailing slash, and a rule the
// user wrote by hand may be in either spelling, so both count. Every function
// that reads an exclude file matches through this one predicate.
func namesExcludeRule(line, name string) bool {
	return line == name || line == name+"/"
}
