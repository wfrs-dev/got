package command

import (
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"
	"unicode/utf8"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/paths"
	"github.com/wfrs-dev/got/internal/template"
)

type ApplyCommand struct {
	*flaggy.Subcommand
	dryRun bool
}

func (c *ApplyCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("apply")
	c.Description = fmt.Sprintf(
		"Generate the dotfiles repository files in the `%s` directory",
		fs.UserHomeDir(),
	)

	c.Bool(&c.dryRun, "n", "dry-run", "Print the files that would be written without touching the home directory")

	return c.Subcommand
}

func (c ApplyCommand) IsUsed() bool {
	return c.Used
}

func (c ApplyCommand) Execute() error {
	appDir := fs.UserAppDir()
	if appDir == "" {
		return errors.New("app directory not found")
	}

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
		return fmt.Errorf("error walking %q: %w", appDir, err)
	}

	if len(rels) == 0 {
		return errors.New("nothing to do")
	}

	sort.Strings(rels)

	for _, rel := range rels {
		kind, err := applyFile(rel, c.dryRun)
		if err != nil {
			return err
		}
		if c.dryRun {
			fmt.Printf("[dry-run] would %s %s\n", kind, filepath.Join(fs.UserHomeDir(), rel))
		}
	}

	return nil
}

// applyFile writes the repository file stored at the given repository-relative
// path to the mirrored path inside the home directory. Text files are rendered
// as templates, everything else is copied verbatim. It reports which operation
// it performed so a dry run can describe it, and performs nothing when dryRun is
// set.
func applyFile(rel string, dryRun bool) (kind string, err error) {
	repoPath, homePath, err := paths.Resolve(rel)
	if err != nil {
		return "", err
	}

	info, err := os.Stat(repoPath)
	if err != nil {
		return "", fmt.Errorf("can't read `%s`: %w", rel, err)
	}

	if info.Mode().IsRegular() && isTextFile(repoPath) {
		if dryRun {
			return "render", nil
		}
		if err := template.Render(rel, nil); err != nil {
			return "", fmt.Errorf("can't render file `%s`: %w", rel, err)
		}
		return "render", nil
	}

	if dryRun {
		return "copy", nil
	}
	if err := fs.Copy(repoPath, homePath); err != nil {
		return "", fmt.Errorf("can't copy file `%s`: %w", rel, err)
	}

	return "copy", nil
}

func isTextFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}

	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()

	return isTextReader(file)
}

func isTextReader(r io.Reader) bool {
	buf := make([]byte, 4096)
	pending := make([]byte, 0, utf8.UTFMax)

	for {
		n, err := r.Read(buf)

		if n > 0 {
			chunk := append(pending, buf[:n]...)

			if containsNullByte(chunk) {
				return false
			}

			if !utf8.FullRune(chunk) {
				pending = append(pending[:0], chunk...)
			} else {
				valid := utf8.Valid(chunk)
				if !valid {
					i := len(chunk) - 1

					for i >= 0 && chunk[i]&0xC0 == 0x80 {
						i--
					}

					if i < 0 {
						return false
					}

					pending = append(pending[:0], chunk[i:]...)

					if !utf8.Valid(chunk[:i]) {
						return false
					}
				} else {
					pending = pending[:0]
				}
			}
		}

		if err == io.EOF {
			return len(pending) == 0
		}

		if err != nil {
			return false
		}
	}
}

func containsNullByte(data []byte) bool {
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}
