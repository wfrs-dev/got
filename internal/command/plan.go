package command

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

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
	// KindRender executes the repository file as a Go template.
	KindRender Kind = iota
	// KindCopy copies the repository file verbatim.
	KindCopy
)

// templateSuffix marks a store entry as a Go template. The name is what decides
// how a file is deployed, never its bytes: a regular file that does not carry
// the suffix is copied exactly as it is stored, `{{` and all.
const templateSuffix = ".tmpl"

// isTemplate reports whether the store entry named rel must be rendered.
func isTemplate(rel string) bool {
	return strings.HasSuffix(rel, templateSuffix)
}

// destinationRel is the path a store entry is deployed to: its own name with
// exactly one template suffix dropped. `.bashrc.tmpl` lands on `.bashrc` and
// `.config/foo/bar.conf.tmpl` on `.config/foo/bar.conf`.
func destinationRel(rel string) string {
	return strings.TrimSuffix(rel, templateSuffix)
}

// namesAFile reports whether rel still ends in a path element that can name a
// file. Dropping the suffix from `dir/.tmpl` leaves a trailing separator, and
// from `..tmpl` a single dot: neither names a file, and writing either would put
// a regular file where a directory belongs.
//
// The separator is the platform's, because that is what walked the store. On POSIX
// a backslash is an ordinary byte in a file name, so reading it as a separator
// there would refuse an entry whose destination is a valid file.
func namesAFile(rel string) bool {
	last := lastPathElement(rel)

	return last != "" && last != "." && last != ".."
}

// lastPathElement returns the text after the last path separator in rel.
func lastPathElement(rel string) string {
	return rel[strings.LastIndexByte(rel, byte(filepath.Separator))+1:]
}

func (k Kind) String() string {
	if k == KindRender {
		return "render"
	}

	return "copy"
}

// Entry is one resolved step: the mirrored pair, the bytes the home directory
// should hold and the change writing them would make.
type Entry struct {
	// Rel is the store entry's own name, which is what the user edits and what
	// reports and error messages name. It keeps the template suffix.
	Rel      string
	RepoPath string
	// HomePath is where the bytes land: Rel itself, or, for a template, Rel with
	// its suffix dropped, resolved inside the home directory.
	HomePath string
	Kind     Kind
	Action   Action
	// Content is what the home directory should hold. It is set for a regular
	// file: rendered for a `.tmpl` entry, read as it is for a copied one. A
	// symbolic link or another irregular entry carries none, because it cannot be
	// compared by content.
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

// templateDataFile is where the store keeps the values its templates read. It
// lives inside the state directory, which the walk already skips for the same
// reason it skips `.git`: it describes the store instead of being a dotfile the
// store deploys, so it never reaches the home directory.
const templateDataFile = "template-data.yaml"

// templateDataPath is the store's data file.
func templateDataPath(appDir string) string {
	return filepath.Join(appDir, stateDirName, templateDataFile)
}

// BuildStorePlan builds the plan for the store at appDir with the data its
// templates read. It is the single entry point apply and the reports behind
// status and diff use, which is what keeps all three on one rule and one data
// file.
//
// The data is loaded before the walk, so a data file that cannot be understood
// fails the run while the home directory is still untouched.
func BuildStorePlan(appDir string) (Plan, error) {
	data, err := template.LoadData(templateDataPath(appDir))
	if err != nil {
		return nil, err
	}

	return buildPlan(appDir, data)
}

// buildPlan walks the repository, resolves every file's mirrored pair, renders
// the templates in memory and compares each destination. Building the whole plan
// before writing anything is what stops a broken template from leaving half the
// repository already applied.
//
// It is unexported on purpose: BuildStorePlan is the one entry point, so no
// caller can build a plan that skips reading the store's data file.
func buildPlan(appDir string, data any) (Plan, error) {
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

	// Two store entries can reach the same destination, since a template drops
	// its suffix: `.bashrc` and `.bashrc.tmpl` both write `~/.bashrc`. The plan is
	// built before anything is written, so refusing here refuses the whole run
	// instead of letting the later entry silently win.
	if err := plan.checkDestinations(); err != nil {
		return nil, err
	}

	return plan, nil
}

// checkDestinations refuses a plan in which two store entries write the same
// destination, naming both entries the user can rename.
func (p Plan) checkDestinations() error {
	return p.checkDestinationsFor(runtime.GOOS)
}

// checkDestinationsFor is checkDestinations for a named platform, so the one rule
// that depends on the platform can be exercised where the tests run.
func (p Plan) checkDestinationsFor(goos string) error {
	key := func(path string) string {
		if foldsCase(goos) {
			return strings.ToLower(path)
		}

		return path
	}

	type owned struct {
		rel  string
		path string
	}

	owner := make(map[string]owned, len(p))
	for _, entry := range p {
		k := key(entry.HomePath)
		if prev, taken := owner[k]; taken {
			if prev.path == entry.HomePath {
				return fmt.Errorf(
					"`%s` and `%s` both write `%s`, so one of them has to be renamed",
					prev.rel,
					entry.Rel,
					entry.HomePath,
				)
			}

			// The paths differ, so only the case distinguishes them, and the
			// platform treats them as one file.
			return fmt.Errorf(
				"`%s` and `%s` differ only in case and are the same file here, so one of them has to be renamed",
				prev.rel,
				entry.Rel,
			)
		}

		owner[k] = owned{rel: entry.Rel, path: entry.HomePath}
	}

	// Two destinations can also collide as a parent and its child: a template
	// `foo.tmpl` would write `~/.foo` as a file while `foo/.bashrc` needs `~/.foo`
	// to be a directory. A run that writes the file first and then fails on the
	// child leaves the home directory half applied, so this is refused as well.
	// The plan is ordered, so the first conflict named is always the same one.
	for _, entry := range p {
		for parent := filepath.Dir(key(entry.HomePath)); parent != filepath.Dir(parent); parent = filepath.Dir(parent) {
			if prev, taken := owner[parent]; taken {
				return fmt.Errorf(
					"`%s` writes `%s` as a file while `%s` needs it to be a directory",
					prev.rel,
					parent,
					entry.Rel,
				)
			}
		}
	}

	return nil
}

// foldsCase reports whether the platform's filesystems normally compare paths
// without case, which is what Windows and macOS do. A store is meant to travel
// between platforms, so there a destination that differs only by case is refused
// instead of letting one entry silently overwrite the other. Linux compares paths
// byte for byte, and refusing the same store there would be a false alarm.
func foldsCase(goos string) bool {
	return goos == "windows" || goos == "darwin"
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

// buildEntry resolves one repository file, renders it when its name says it is a
// template and decides what writing it would change.
func buildEntry(rel string, data any) (Entry, error) {
	// The two sides are resolved from their own names, because a template's store
	// name and destination name differ by the suffix: the repository side keeps
	// the entry the user edits, and the home side is where its bytes land.
	destRel := destinationRel(rel)
	if !namesAFile(destRel) {
		return Entry{}, fmt.Errorf(
			"store entry `%s` has no file name left once the template suffix is dropped",
			rel,
		)
	}

	repoPath, err := paths.ResolveRepo(rel)
	if err != nil {
		return Entry{}, err
	}

	homePath, err := paths.ResolveHome(destRel)
	if err != nil {
		return Entry{}, err
	}

	info, err := os.Stat(repoPath)
	if err != nil {
		return Entry{}, fmt.Errorf("can't read the store entry `%s`: %w", rel, pathless(err))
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
	case regular && isTemplate(rel):
		content, err := template.RenderFile(repoPath, data)
		if err != nil {
			return Entry{}, fmt.Errorf("can't render the store entry `%s`: %w", rel, pathless(err))
		}
		entry.Kind = KindRender
		entry.Content = content
	case regular:
		content, err := os.ReadFile(repoPath)
		if err != nil {
			return Entry{}, fmt.Errorf("can't read the store entry `%s`: %w", rel, pathless(err))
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

// pathless returns err with the path the operating system attached to it
// removed, so a message that names the file the user can act on does not name
// the same file a second time, in a spelling the user never typed.
//
// The operation and the cause are kept, and the cause stays wrapped, so the
// sentinels it carries still match with errors.Is.
func pathless(err error) error {
	var pathErr *iofs.PathError
	if errors.As(err, &pathErr) {
		return fmt.Errorf("%s: %w", pathErr.Op, pathErr.Err)
	}

	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return fmt.Errorf("%s: %w", linkErr.Op, linkErr.Err)
	}

	return err
}

// actionFor compares the plan entry with its destination.
func actionFor(entry Entry, regular bool) (Action, error) {
	info, err := os.Stat(entry.HomePath)
	if errors.Is(err, iofs.ErrNotExist) {
		return ActionCreate, nil
	}
	if err != nil {
		return ActionIdentical, fmt.Errorf("can't read the destination `%s`: %w", entry.HomePath, pathless(err))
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
		return fmt.Errorf("can't create directory for `%s`: %w", e.HomePath, pathless(err))
	}

	// An irregular repository entry, such as a symbolic link, has no content the
	// plan could write, so it keeps the copy path. That path is out of scope for
	// the inode replacement below.
	if !e.Regular {
		// The entry is not named here: Plan.Apply already names the file the user
		// can act on, and repeating it would say the same name twice in one sentence.
		if err := fs.Copy(e.RepoPath, e.HomePath); err != nil {
			return fmt.Errorf("can't copy: %w", err)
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

// replace writes the entry's content over the destination it resolved for it,
// with the mode the destination must end up with.
func (e Entry) replace() error {
	dest, err := e.destination()
	if err != nil {
		return err
	}

	return writeReplacing(dest, e.Content, e.mode(dest), e.HomePath)
}

// writeReplacing writes content at dest through a temporary file beside it and a
// rename, leaving dest with the given mode.
//
// Writing in place would go through the destination's inode. When $HOME/.x is a
// hard link to a file outside the home directory, truncating and rewriting it
// would put the repository bytes into that outside file while still reporting
// success. Renaming replaces the inode, so the hard link is broken, and it never
// leaves a half written destination behind because the old file stays intact
// until the new one is complete.
//
// label is what error messages name, so a caller can report the path a user
// typed instead of the resolved one.
func writeReplacing(dest string, content []byte, mode os.FileMode, label string) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("can't create directory for `%s`: %w", label, pathless(err))
	}

	tmp, err := os.CreateTemp(dir, ".got-tmp-"+filepath.Base(dest)+"-*")
	if err != nil {
		return fmt.Errorf("can't create a temporary file for `%s`: %w", label, pathless(err))
	}
	tmpPath := tmp.Name()

	_, writeErr := tmp.Write(content)
	closeErr := tmp.Close()
	if writeErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", label, pathless(writeErr))
	}
	if closeErr != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", label, pathless(closeErr))
	}

	// The mode is applied before the rename, so the destination never appears
	// with the temporary file's own mode.
	if err := os.Chmod(tmpPath, mode); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", label, pathless(err))
	}

	if err := os.Rename(tmpPath, dest); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("can't write `%s`: %w", label, pathless(err))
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

		return "", fmt.Errorf("can't read the destination `%s`: %w", e.HomePath, pathless(err))
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return e.HomePath, nil
	}

	link, err := os.Readlink(e.HomePath)
	if err != nil {
		return "", fmt.Errorf("can't read the symbolic link `%s`: %w", e.HomePath, pathless(err))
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
	home, err := fs.UserHomeDir()
	if err != nil || home == "" {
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
