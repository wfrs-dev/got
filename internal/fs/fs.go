package fs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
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

func UserAppDir() (string, error) {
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
		return "", errors.New("user data directory not found")
	}

	dir := filepath.Join(baseDir, "uchi")

	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	return dir, nil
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

func Editor(path string) error {
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = os.Getenv("VISUAL")
	}

	if editor == "" {
		if runtime.GOOS == "windows" {
			editor = "notepad"
		} else {
			editor = "vi"
		}
	}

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
