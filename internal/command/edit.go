package command

import (
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/integrii/flaggy"
	fuzzyfinder "github.com/ktr0731/go-fuzzyfinder"

	"github.com/wfrs-dev/got/internal/fs"
)

const maxPreviewBytes = 64 * 1024 // 64 KB preview

type EditCommand struct {
	*flaggy.Subcommand
	filename string
}

func (c *EditCommand) Setup() *flaggy.Subcommand {
	c.Subcommand = flaggy.NewSubcommand("edit")
	c.Description = "Edit the file stored in the dotfiles repository"

	return c.Subcommand
}

func (c EditCommand) Execute() error {
	appDir := fs.UserAppDir()
	if appDir == "" {
		return fmt.Errorf("can't find User app dir: AppDir is empty")
	}

	path, err := selectFile(appDir)
	if err != nil {
		return err
	}

	return openSelection(path, fs.Editor)
}

// openSelection opens the selected store file. A cancelled selection is not a
// failure and must not reach the editor: the editor would start on an empty path.
// The opener is a parameter so the decision can be exercised without a terminal.
func openSelection(path string, open func(string) error) error {
	if path == "" {
		return nil
	}

	return open(path)
}

func (c EditCommand) IsUsed() bool {
	return c.Used
}

func selectFile(rootDir string) (string, error) {
	if rootDir == "" {
		rootDir = "."
	}

	var files []string
	err := filepath.WalkDir(rootDir, func(path string, d iofs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if errors.Is(walkErr, iofs.ErrPermission) {
				return nil
			}
			return walkErr
		}
		if !d.IsDir() {
			files = append(files, filepath.Clean(path))
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("error walking %q: %w", rootDir, err)
	}

	if len(files) == 0 {
		return "", fmt.Errorf("the store at `%s` has no files to edit", rootDir)
	}

	idx, err := fuzzyfinder.Find(
		files,
		func(i int) string {
			return files[i]
		},
		fuzzyfinder.WithPreviewWindow(func(i, w, h int) string {
			if i < 0 || i >= len(files) {
				return ""
			}
			return buildPreview(files[i], w, h)
		}),
	)
	if err != nil {
		if errors.Is(err, fuzzyfinder.ErrAbort) {
			return "", nil
		}
		return "", fmt.Errorf("fuzzyfinder error: %w", err)
	}

	return files[idx], nil
}

func buildPreview(path string, width, height int) string {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Sprintf("can't open file:\n%v", err)
	}
	defer f.Close()

	// Read one byte past the sample: only a full buffer proves the file holds
	// more than the preview can show, so the marker never claims a cut that
	// did not happen.
	buf := make([]byte, maxPreviewBytes+1)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Sprintf("can't read file:\n%v", err)
	}
	truncated := err == nil
	if truncated {
		n = maxPreviewBytes // the probe byte only says "there is more", it is not shown
	}
	sample := buf[:n]

	if !fs.IsPlainText(sample) {
		mimeType := http.DetectContentType(sample)
		return fmt.Sprintf("[`%s` is not plain text]\nPath: %s", mimeType, path)
	}

	content := string(sample)
	if truncated {
		content += "\n\n... [Truncated file for preview] ..."
	}

	if height > 1 {
		lines := strings.Split(content, "\n")
		if len(lines) > height {
			content = strings.Join(lines[:height], "\n")
		}
	}
	_ = width

	return content
}
