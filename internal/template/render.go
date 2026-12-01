package template

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/wfrs-dev/got/internal/paths"
)

// Render executes the repository file stored at the given repository-relative
// path as a text/template and writes the result to the mirrored path inside the
// home directory.
//
// The rendered file keeps the mode of its repository source, so an executable
// script stays executable. Missing parent directories are created.
func Render(rel string, data any) error {
	repoPath, homePath, err := paths.Resolve(rel)
	if err != nil {
		return err
	}

	info, err := os.Stat(repoPath)
	if err != nil {
		return fmt.Errorf("can't read template `%s`: %w", rel, err)
	}

	source, err := os.ReadFile(repoPath)
	if err != nil {
		return fmt.Errorf("can't read template `%s`: %w", rel, err)
	}

	tmpl, err := template.New(filepath.Base(rel)).Parse(string(source))
	if err != nil {
		return fmt.Errorf("can't parse template `%s`: %w", rel, err)
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return fmt.Errorf("can't render template `%s`: %w", rel, err)
	}

	// A template asking for data that is not available renders as "<no value>".
	// Writing that into the home directory would silently replace a working
	// config, so it is treated as a failure instead. A plain file that already
	// contains the literal text is left alone.
	placeholder := []byte("<no value>")
	if bytes.Contains(buf.Bytes(), placeholder) && !bytes.Contains(source, placeholder) {
		return fmt.Errorf("template `%s` needs data that is not available", rel)
	}

	if err := os.MkdirAll(filepath.Dir(homePath), 0o755); err != nil {
		return fmt.Errorf("can't create directory for `%s`: %w", homePath, err)
	}

	// The source mode applies only when the file is created. An existing
	// destination keeps the mode it already has: adopting the repository's bits
	// would widen a file that was already in place, turning a private 0600 config
	// into a 0644 one.
	if err := os.WriteFile(homePath, buf.Bytes(), info.Mode().Perm()); err != nil {
		return fmt.Errorf("can't write `%s`: %w", homePath, err)
	}

	return nil
}
