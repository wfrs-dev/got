package command

import (
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/integrii/flaggy"
	"github.com/wfrs-dev/got/internal/fs"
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

	// The plan resolves and renders everything before the first write, so a
	// template that cannot render leaves the home directory untouched instead of
	// half applied.
	plan, err := BuildPlan(appDir, nil)
	if err != nil {
		return err
	}
	if len(plan) == 0 {
		return errors.New("nothing to do")
	}

	if c.dryRun {
		plan.Report(os.Stdout)
		return nil
	}

	return plan.Apply()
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
