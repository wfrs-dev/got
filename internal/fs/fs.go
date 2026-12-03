package fs

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wfrs-dev/got/internal/tui"
)

func Touch(name string) error {
	if _, err := os.Stat(name); os.IsNotExist(err) {
		file, err := os.Create(name)
		if err != nil {
			return fmt.Errorf("fn:Touch#create: %w", err)
		}
		return file.Close()
	} else if err != nil {
		return fmt.Errorf("fn:Touch: %w", err)
	}

	now := time.Now()
	return os.Chtimes(name, now, now)
}

func UserHomeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if home != "" {
		return home
	}

	return os.Getenv("HOME")
}

func UserAppDir() string {
	var baseDir string
	switch runtime.GOOS {
	case "windows":
		baseDir = os.Getenv("LOCALAPPDATA")
	case "darwin":
		baseDir = filepath.Join(os.Getenv("HOME"), "Library", "Application Support")
	default:
		baseDir = os.Getenv("XDG_DATA_HOME")
		if baseDir == "" {
			baseDir = filepath.Join(os.Getenv("HOME"), ".local", "share")
		}
	}

	if baseDir == "" {
		return ""
	}

	dir := filepath.Join(baseDir, "got")

	if err := os.MkdirAll(dir, 0755); err != nil {
		return ""
	}

	return dir
}

func Exists(path string, checkDir ...bool) (bool, error) {
	info, err := os.Stat(path)
	if err == nil {
		if len(checkDir) > 0 && checkDir[0] {
			return info.IsDir(), nil
		}
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}

	return false, err
}

// EditorName is the editor a path is opened with: EDITOR, then VISUAL, then the
// platform's default. It is separate from Editor so the choice can be observed
// without starting a process.
func EditorName() string {
	if editor := os.Getenv("EDITOR"); editor != "" {
		return editor
	}
	if editor := os.Getenv("VISUAL"); editor != "" {
		return editor
	}
	if runtime.GOOS == "windows" {
		return "notepad"
	}

	return "vi"
}

func Editor(path string) error {
	editor := EditorName()

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", editor, path)
	} else {
		cmd = exec.Command("sh", "-c", editor+" \"$@\"", "_", path)
	}

	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

func Copy(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return fmt.Errorf("error to read source `%q`: %w", src, err)
	}

	if info.IsDir() {
		return copyDir(src, dst, info.Mode())
	}
	return copyFile(src, dst, info.Mode())
}

func copyDir(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(dst, mode.Perm()); err != nil {
		return fmt.Errorf("error creating destination directory `%q`: %w", dst, err)
	}

	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		targetPath := filepath.Join(dst, relPath)

		if d.IsDir() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			return os.MkdirAll(targetPath, info.Mode().Perm())
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyFile(path, targetPath, info.Mode())
	})
}

func copyFile(src, dst string, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("error creating directory for `%q``: %w", dst, err)
	}

	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("error opening source file `%q`: %w", src, err)
	}
	defer in.Close()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm())
	if err != nil {
		return fmt.Errorf("error creating destination file `%q`: %w", dst, err)
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return fmt.Errorf("error copying content from `%q` to `%q`: %w", src, dst, err)
	}

	fmt.Println(
		tui.Colorize("<blue> \uF0C5 %s \uF061 %s</>", PrettyPath(src), PrettyPath(dst)),
	)

	return out.Close()
}

// PrettyPath shortens a path inside the home directory to a "~/" form so a
// progress line stays readable, and leaves any other path untouched.
func PrettyPath(path string) string {
	home := UserHomeDir()
	if home == "" {
		return path
	}

	rel, err := filepath.Rel(home, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	if rel == "." {
		return "~"
	}

	return "~/" + filepath.ToSlash(rel)
}

func IsPlainText(sample []byte) bool {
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
