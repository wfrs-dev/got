// Package template renders the text files of a dotfiles repository.
//
// Rendering is deliberately pure: RenderFile returns the bytes a caller would
// write, and never touches the home directory. Planning and writing belong to
// the command package, which resolves the mirrored pair once and validates the
// whole plan before the first write.
package template

import (
	"bytes"
	"errors"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"gopkg.in/yaml.v3"
)

// RenderFile executes the template stored at the given absolute repository path
// and returns the bytes to write. It reads and parses the file but writes
// nothing, so a caller planning many writes can validate all of them before
// touching the home directory.
//
// The returned errors deliberately carry no path: the caller names the file it
// asked about, using the repository-relative name the user knows.
func RenderFile(repoPath string, data any) ([]byte, error) {
	source, err := os.ReadFile(repoPath)
	if err != nil {
		return nil, fmt.Errorf("can't read template: %w", err)
	}

	// A template asking for data that is not available renders as "<no value>".
	// Writing that into the home directory would silently replace a working
	// config, so it is treated as a failure instead. Literal occurrences in the
	// source are ordinary text, not unresolved data: they are swapped for a
	// sentinel before parsing and restored after execution. Only a placeholder
	// produced by execution marks a failure, and a literal that a branch never
	// emits cannot hide one.
	const (
		placeholder = "<no value>"
		sentinel    = "\x00got-literal-no-value\x00"
	)

	masked := strings.ReplaceAll(string(source), placeholder, sentinel)

	tmpl, err := template.New(filepath.Base(repoPath)).Parse(masked)
	if err != nil {
		return nil, fmt.Errorf("can't parse template: %w", err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return nil, fmt.Errorf("can't render template: %w", err)
	}

	if bytes.Contains(buf.Bytes(), []byte(placeholder)) {
		return nil, errors.New("template needs data that is not available")
	}

	return bytes.ReplaceAll(buf.Bytes(), []byte(sentinel), []byte(placeholder)), nil
}

// LoadData reads the values templates execute with from the given file and
// returns them as the top level fields templates address, such as `{{.theme}}`
// for a file holding `theme: dark`.
//
// A file that does not exist is not an error: a store without a data file is a
// store whose templates use no data, which is what `nil` data means. So is a
// file with no entries, because an empty mapping says the same as no file at all.
// Everything else that goes wrong names the file, since it is what the user has
// to edit: an unreadable file, and content that is not a YAML mapping.
func LoadData(path string) (any, error) {
	info, err := os.Stat(path)
	if err != nil {
		// Nothing there is not an error, but something that exists and cannot be
		// read is: a dangling symbolic link reports "not exist" as well, and
		// treating it as absent would run every template with no data at all.
		if errors.Is(err, iofs.ErrNotExist) {
			if _, linkErr := os.Lstat(path); linkErr == nil {
				return nil, fmt.Errorf("can't read template data `%s`: %w", path, err)
			}

			return nil, nil
		}

		return nil, fmt.Errorf("can't read template data `%s`: %w", path, err)
	}

	// A regular file is what carries the mapping. Anything else at this path is
	// refused before the read: reading a directory fails anyway, but a FIFO would
	// block and a device would not end, and a data file is neither. A symbolic
	// link is followed, because keeping the data file somewhere else is fine.
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("template data `%s` is not a regular file", path)
	}

	source, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("can't read template data `%s`: %w", path, err)
	}

	// A blank file, and one holding only comments, carries no entries to decode.
	if len(bytes.TrimSpace(source)) == 0 {
		return nil, nil
	}

	// The target is a mapping so that a sequence or a bare scalar is refused
	// instead of silently producing data no template can address.
	var data map[string]any
	if err := yaml.Unmarshal(source, &data); err != nil {
		return nil, fmt.Errorf("template data `%s` is not a YAML mapping: %w", path, err)
	}

	if len(data) == 0 {
		return nil, nil
	}

	return data, nil
}
