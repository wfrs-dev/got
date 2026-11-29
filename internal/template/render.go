package template

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/wfrs-dev/got/internal/fs"
)

func Render(filep string, data any) error {
	home := fs.UserHomeDir()
	app := fs.UserAppDir()

	tmpl, err := template.New(filep).ParseFiles(filepath.Join(app, filep))
	if err != nil {
		panic(err)
	}
	var buf bytes.Buffer
	err = tmpl.Execute(&buf, data)
	if err != nil {
		return fmt.Errorf("can't render file: %w", err)
	}

	return os.WriteFile(filepath.Join(home, filep), buf.Bytes(), 0644)
}
