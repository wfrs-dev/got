package command

import (
	"bufio"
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

	if !fs.IsPlainText(sample) {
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


package main

import (
	"io"
	"os"
	"unicode/utf8"
)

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
