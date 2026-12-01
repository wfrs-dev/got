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
	"os"
	"path/filepath"
	"strings"
	"text/template"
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
