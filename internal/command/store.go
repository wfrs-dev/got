package command

import "github.com/wfrs-dev/got/internal/fs"

// storeDir resolves the store directory and creates it when it is missing: the
// repository is a mirror of the home directory, so a command that resolves a path
// inside it needs the directory to exist before the resolution validates it.
//
// Creating it is an explicit step here rather than a getter's side effect, and
// every command that reads or writes the repository goes through this one, so the
// store is created exactly by the commands that need it.
func storeDir() (string, error) {
	if err := fs.EnsureStore(); err != nil {
		return "", err
	}

	return fs.UserAppDir()
}
