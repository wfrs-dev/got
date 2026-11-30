package command

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/paths"
	"github.com/wfrs-dev/got/internal/template"
)

// Action is what writing a plan entry does to its mirrored path in the home
// directory.
type Action int

const (
	// ActionCreate writes a file the home directory does not have yet.
	ActionCreate Action = iota
	// ActionOverwrite replaces a file whose content differs.
	ActionOverwrite
	// ActionIdentical leaves a file that already matches untouched.
	ActionIdentical
)

func (a Action) String() string {
	switch a {
	case ActionCreate:
		return "create"
	case ActionOverwrite:
		return "overwrite"
	default:
		return "identical"
	}
}

// Kind is how a repository file reaches the home directory.
type Kind int

const (
	// KindRender interprets the repository file as a text template.
	KindRender Kind = iota
	// KindCopy copies the repository file verbatim.
	KindCopy
)

func (k Kind) String() string {
	if k == KindRender {
		return "render"
	}

	return "copy"
}

// Entry is one resolved step: the mirrored pair, the bytes the home directory
// should hold and the change writing them would make.
type Entry struct {
	Rel      string
	RepoPath string
	HomePath string
	Kind     Kind
	Action   Action
	// Content is what the home directory should hold. It is set for a text file
	// and for a regular file that is copied verbatim; a symbolic link or another
	// irregular entry carries none, because it cannot be compared by content.
	Content []byte
	// Perm applies only when the plan creates the file. An existing destination
	// keeps the mode it already has, so a private 0600 config never widens.
	Perm os.FileMode
}

// Plan is the ordered set of entries for one repository.
type Plan []Entry

// BuildPlan walks the repository, resolves every file's mirrored pair, renders
// the text ones in memory and compares each destination. Building the whole plan
// before writing anything is what stops a broken template from leaving half the
// repository already applied.
func BuildPlan(appDir string, data any) (Plan, error) {
	var rels []string

	err := filepath.WalkDir(appDir, func(path string, d iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, iofs.ErrPermission) {
				return nil
			}
			return walkErr
		}
		// The repository's own version control metadata is not a dotfile to
		// deploy: mirroring it would overwrite $HOME/.git. A linked worktree or a
		// submodule keeps a `.git` file here instead of a directory.
		if path == filepath.Join(appDir, ".git") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}

		rel, err := paths.FromAbs(appDir, path)
		if err != nil {
			return err
		}
		rels = append(rels, rel)

		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("error walking %q: %w", appDir, err)
	}

	sort.Strings(rels)

	plan := make(Plan, 0, len(rels))
	for _, rel := range rels {
		entry, err := buildEntry(rel, data)
		if err != nil {
			return nil, err
		}

		plan = append(plan, entry)
	}

	return plan, nil
}

// buildEntry resolves one repository file, renders it when it is text and
// decides what writing it would change.
func buildEntry(rel string, data any) (Entry, error) {
	repoPath, homePath, err := paths.Resolve(rel)
	if err != nil {
		return Entry{}, err
	}

	info, err := os.Stat(repoPath)
	if err != nil {
		return Entry{}, fmt.Errorf("can't read `%s`: %w", rel, err)
	}

	entry := Entry{
		Rel:      rel,
		RepoPath: repoPath,
		HomePath: homePath,
		Kind:     KindCopy,
		Perm:     info.Mode().Perm(),
	}

	// Only a regular file can be compared with its destination and rendered.
	regular := info.Mode().IsRegular()

	switch {
	case regular && isTextFile(repoPath):
		content, err := template.RenderFile(repoPath, data)
		if err != nil {
			return Entry{}, fmt.Errorf("can't render file `%s`: %w", rel, err)
		}
		entry.Kind = KindRender
		entry.Content = content
	case regular:
		content, err := os.ReadFile(repoPath)
		if err != nil {
			return Entry{}, fmt.Errorf("can't read `%s`: %w", rel, err)
		}
		entry.Content = content
	}

	action, err := actionFor(entry, regular)
	if err != nil {
		return Entry{}, err
	}
	entry.Action = action

	return entry, nil
}

// actionFor compares the plan entry with its destination.
func actionFor(entry Entry, regular bool) (Action, error) {
	info, err := os.Stat(entry.HomePath)
	if errors.Is(err, iofs.ErrNotExist) {
		return ActionCreate, nil
	}
	if err != nil {
		return ActionIdentical, fmt.Errorf("can't read `%s`: %w", entry.Rel, err)
	}
	if info.IsDir() {
		return ActionIdentical, fmt.Errorf("can't write file `%s`: the destination is a directory", entry.Rel)
	}

	// Anything that is not a regular file on both sides cannot be compared, so
	// it is replaced rather than skipped.
	if !regular || !info.Mode().IsRegular() {
		return ActionOverwrite, nil
	}

	existing, err := os.ReadFile(entry.HomePath)
	if err != nil {
		// A destination that cannot be read cannot be compared either, so it is
		// replaced instead of refused: a write-only file stays updatable.
		return ActionOverwrite, nil
	}
	if bytes.Equal(existing, entry.Content) {
		return ActionIdentical, nil
	}

	return ActionOverwrite, nil
}

// Apply writes every entry that is not identical.
func (p Plan) Apply() error {
	for _, entry := range p {
		if entry.Action == ActionIdentical {
			continue
		}

		if err := entry.write(); err != nil {
			// Every error the plan produces names the repository-relative file,
			// which is what the user can act on.
			return fmt.Errorf("can't write file `%s`: %w", entry.Rel, err)
		}
	}

	return nil
}

// Report describes the plan on the given writer without touching the home
// directory.
func (p Plan) Report(w io.Writer) {
	for _, entry := range p {
		if entry.Action == ActionIdentical {
			fmt.Fprintf(w, "[dry-run] would leave %s unchanged\n", entry.HomePath)
			continue
		}

		fmt.Fprintf(w, "[dry-run] would %s %s\n", entry.Kind, entry.HomePath)
	}
}

func (e Entry) write() error {
	if err := os.MkdirAll(filepath.Dir(e.HomePath), 0o755); err != nil {
		return fmt.Errorf("can't create directory for `%s`: %w", e.HomePath, err)
	}

	if e.Kind == KindCopy {
		if err := fs.Copy(e.RepoPath, e.HomePath); err != nil {
			return fmt.Errorf("can't copy file `%s`: %w", e.Rel, err)
		}

		return nil
	}

	// The mode applies only when the file is created; os.WriteFile leaves an
	// existing destination with the mode it already has.
	if err := os.WriteFile(e.HomePath, e.Content, e.Perm); err != nil {
		return fmt.Errorf("can't write `%s`: %w", e.HomePath, err)
	}

	return nil
}
