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
	"github.com/wfrs-dev/got/internal/tui"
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
	// Regular reports whether the repository entry is a regular file, which is
	// what decides between writing the planned content and copying it as it is.
	// Content alone cannot decide it: a regular text file may render to nothing.
	Regular bool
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
		// The repository's own control entries are not dotfiles to deploy. A
		// linked worktree or a submodule keeps a `.git` file here instead of a
		// directory, so a file is skipped as well.
		if isRepositoryMetadata(appDir, path) {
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

// isRepositoryMetadata reports whether path is one of the repository's own
// top level control entries, which describe the repository instead of being a
// dotfile it deploys.
//
// Mirroring `.git` would overwrite $HOME/.git. Mirroring the directory got keeps
// its own state in would copy the backup snapshots into the home directory and
// then back up the backups on every later run. Only the top level counts, so a
// nested `.git` or `.got` inside a repository subdirectory still deploys.
func isRepositoryMetadata(appDir, path string) bool {
	if filepath.Dir(path) != appDir {
		return false
	}

	switch filepath.Base(path) {
	case ".git", stateDirName:
		return true
	default:
		return false
	}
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
	entry.Regular = regular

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

// Apply writes every entry that is not identical, after backing up what it
// replaces.
func (p Plan) Apply() error {
	dir, err := p.snapshot()
	if err != nil {
		return err
	}
	if dir != "" {
		fmt.Println(
			tui.Colorize(
				"<blue> backup of %d file(s) in %s</>",
				p.overwriteCount(),
				fs.PrettyPath(dir),
			),
		)
	}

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

		if entry.Action == ActionOverwrite {
			fmt.Fprintf(w, "[dry-run] would back up %s before overwriting it\n", entry.HomePath)
		}

		fmt.Fprintf(w, "[dry-run] would %s %s\n", entry.Kind, entry.HomePath)
	}
}

func (e Entry) write() error {
	if err := os.MkdirAll(filepath.Dir(e.HomePath), 0o755); err != nil {
		return fmt.Errorf("can't create directory for `%s`: %w", e.HomePath, err)
	}

	// An irregular repository entry, such as a symbolic link, has no content the
	// plan could write, so it keeps the copy path. That path is out of scope for
	// the inode replacement below.
	if !e.Regular {
		if err := fs.Copy(e.RepoPath, e.HomePath); err != nil {
			return fmt.Errorf("can't copy file `%s`: %w", e.Rel, err)
		}

		return nil
	}

	if err := e.replace(); err != nil {
		return err
	}

	// A copied file keeps announcing itself: it reaches the home directory as
	// bytes the user never sees rendered, and `copy` prints the same line for the
	// same file. The line belongs to the write, so Plan.Apply, which is the only
	// caller reachable outside a dry run and only for a non-identical entry, is
	// what makes it fire.
	if e.Kind == KindCopy {
		fmt.Println(
			tui.Colorize("<blue> \uF0C5 %s \uF061 %s</>", fs.PrettyPath(e.RepoPath), fs.PrettyPath(e.HomePath)),
		)
	}

	return nil
}

// replace writes the entry's content into a temporary file next to the
// destination, gives that file the mode the destination must end up with and
// renames it over the destination.
//
// Writing in place would go through the destination's inode. When $HOME/.x is a
// hard link to a file outside the home directory, truncating and rewriting it
// would put the repository bytes into that outside file while still reporting
// success. Renaming replaces the inode, so the hard link is broken, and it never
// leaves a half written destination behind because the old file stays intact
// until the new one is complete.
//
// A destination that is a symbolic link is followed first: replacing the link
// itself would detach a `~/.bashrc -> ~/dotfiles/bashrc` layout that the mirror
// deliberately supports, and a link is not a hard link, so writing through it
// cannot reach a file outside the home directory.
func (e Entry) replace() error {
	dest, err := e.destination()
	if err != nil {
		return err
	}

	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("can't create directory for `%s`: %w", e.HomePath, err)
	}

	tmp, err := os.CreateTemp(dir, ".got-tmp-"+filepath.Base(dest)+"-*")
	if err != nil {
		return fmt.Errorf("can't create a temporary file for `%s`: %w", e.HomePath, err)
	}
	tmpPath := tmp.Name()

	_, writeErr := tmp.Write(e.Content)
	closeErr := tmp.Close()
	if writeErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", e.HomePath, writeErr)
	}
	if closeErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", e.HomePath, closeErr)
	}

	// The mode is applied before the rename, so the destination never appears
	// with the temporary file's own mode, and an existing destination keeps the
	// mode it already had even though its inode is replaced.
	if err := os.Chmod(tmpPath, e.mode(dest)); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", e.HomePath, err)
	}

	if err := os.Rename(tmpPath, dest); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", e.HomePath, err)
	}

	return nil
}

// destination is the path the entry's bytes must actually land at: the home path
// itself, or the target of a symbolic link at that path.
//
// A link is resolved with Readlink instead of EvalSymlinks so that a dangling
// link still names a target, which the mirror has to create: EvalSymlinks would
// fail on the missing inode and the link would never be usable. A relative link
// target is resolved against the link's own directory, as the kernel does.
func (e Entry) destination() (string, error) {
	info, err := os.Lstat(e.HomePath)
	if err != nil {
		if errors.Is(err, iofs.ErrNotExist) {
			return e.HomePath, nil
		}

		return "", fmt.Errorf("can't read `%s`: %w", e.HomePath, err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return e.HomePath, nil
	}

	link, err := os.Readlink(e.HomePath)
	if err != nil {
		return "", fmt.Errorf("can't read the symbolic link `%s`: %w", e.HomePath, err)
	}

	target := link
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(e.HomePath), target)
	}
	target = filepath.Clean(target)

	// paths refuses a destination whose link resolves outside the home directory,
	// so nothing should reach this point with an escaping target. The check stays
	// here anyway: this is the function that decides where the bytes land, and a
	// later change to the resolution must not turn into a write outside $HOME.
	if !staysInsideHome(target) {
		return "", fmt.Errorf("`%s` resolves to `%s`, which is outside the home directory", e.HomePath, target)
	}

	return target, nil
}

// staysInsideHome reports whether path stays inside the home directory. The
// comparison is lexical because the target of a dangling link does not exist
// yet, so it cannot be resolved; a `..` escape spelled out in a link is what it
// has to catch.
func staysInsideHome(path string) bool {
	home := fs.UserHomeDir()
	if home == "" {
		return false
	}

	roots := []string{home}
	// The home directory itself may be a symbolic link, in which case a link
	// target spelled out with the resolved path is still inside it.
	if resolved, err := filepath.EvalSymlinks(home); err == nil && resolved != home {
		roots = append(roots, resolved)
	}

	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err != nil {
			continue
		}
		if rel == "." || filepath.IsLocal(rel) {
			return true
		}
	}

	return false
}

// mode is the mode the destination must end up with: a file the plan creates
// gets the repository source's mode, and a file that already exists keeps the
// mode it already had, so a private 0600 config never widens. An existing file
// reached through a symbolic link is the destination, so its mode is the one
// that counts.
func (e Entry) mode(dest string) os.FileMode {
	if info, err := os.Stat(dest); err == nil && info.Mode().IsRegular() {
		return info.Mode().Perm()
	}

	return e.Perm
}
