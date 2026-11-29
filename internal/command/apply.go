package command

import (
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
	"github.com/wfrs-dev/got/internal/template"
)

type ApplyCommand struct {
	*flaggy.Subcommand
	path string
}

func (c *ApplyCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("apply")
	c.Description = fmt.Sprintf(
		"Generate the dotfiles repository files in the `%s` directory",
		fs.UserHomeDir(),
	)

	c.AddPositionalValue(
		&c.path,
		"path",
		1,
		true,
		fmt.Sprintf("path to file/directory to add, relative to `%s`", fs.UserHomeDir()),
	)

	return c.Subcommand
}

func (c ApplyCommand) IsUsed() bool {
	return c.Used
}

func (c ApplyCommand) Execute() error {
	if c.path == "" {
		return errors.New("filename cannot be empty")
	}

	appDir := fs.UserAppDir()
	if appDir == "" {
		return fmt.Errorf("can't add `%s`: AppDir is empty", c.path)
	}

	var files []string
	var copies []string
	err := filepath.WalkDir(appDir, func(path string, d iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, iofs.ErrPermission) {
				return nil
			}
			return walkErr
		}
		if !d.IsDir() {
			if isTextFile(path) {
				files = append(files, filepath.Clean(path))
			} else {
				copies = append(copies, filepath.Clean(path))
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("error walking %q: %w", appDir, err)
	}

	if len(files) == 0 && len(copies) == 0 {
		return errors.New("nothing to do")
	}

	var data any
	for _, file := range files {
		if err := template.Render(file, data); err != nil {
			return fmt.Errorf("can't render file '%s': %w", file, err)
		}
	}
	for _, file := range copies {
		if err := fs.Copy(file, filepath.Join(fs.UserHomeDir(), strings.TrimPrefix(file, appDir))); err != nil {
			return fmt.Errorf("can't copy file '%s': %w", file, err)
		}
	}

	return nil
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
