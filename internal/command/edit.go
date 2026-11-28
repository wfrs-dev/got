package command

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	iofs "io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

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

	return fs.Editor(path)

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
		return "", nil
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

	buf := make([]byte, maxPreviewBytes)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Sprintf("can't read file:\n%v", err)
	}
	sample := buf[:n]

	if !isPlainText(sample) {
		mimeType := http.DetectContentType(sample)
		return fmt.Sprintf("[`%s` is not plain text]\nPath: %s", mimeType, path)
	}

	content := string(sample)
	if errors.Is(err, nil) {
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

func isPlainText(sample []byte) bool {
	if len(sample) == 0 {
		return true
	}
	if bytes.IndexByte(sample, 0x00) != -1 {
		return false
	}
	if !utf8.Valid(sample) {
		return false
	}
	mimeType := http.DetectContentType(sample)
	return strings.HasPrefix(mimeType, "text/") || mimeType == "application/octet-stream"
}
