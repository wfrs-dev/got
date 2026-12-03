package command

import (
	"os"
	"runtime"
	"strings"
	"testing"
)

// S3: the store is created by the command that needs it, not by the getter that
// names it.
func TestCommandsCreateTheStoreWhenItIsMissing(t *testing.T) {
	cases := []struct {
		name    string
		wantErr string
		run     func() error
	}{
		{name: "apply", wantErr: "nothing to do", run: func() error { return ApplyCommand{}.Execute() }},
		{name: "add", run: func() error { return AddCommand{path: ".gitconfig"}.Execute() }},
		{
			name:    "copy",
			wantErr: "does not exist in the home directory",
			run:     func() error { return CopyCommand{path: ".gitconfig"}.Execute() },
		},
		{name: "edit", wantErr: "has no files to edit", run: func() error { return EditCommand{}.Execute() }},
		{name: "restore", run: func() error { return RestoreCommand{}.Execute() }},
		{name: "status", run: func() error { return StatusCommand{}.Execute() }},
		{name: "diff", run: func() error { return DiffCommand{}.Execute() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, appDir := sandboxWithoutStore(t)

			if _, err := os.Stat(appDir); !os.IsNotExist(err) {
				t.Fatalf("`%s` exists before the command runs", appDir)
			}

			err := tc.run()

			info, statErr := os.Stat(appDir)
			if statErr != nil {
				t.Fatalf("%s did not create `%s`: %v", tc.name, appDir, statErr)
			}
			if !info.IsDir() {
				t.Errorf("%s created %q, want a directory", tc.name, appDir)
			}

			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("%s returned error: %v", tc.name, err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("%s error = %v, want it to mention %q", tc.name, err, tc.wantErr)
			}
		})
	}
}

// S6: an unresolvable environment is reported as an error naming what to set,
// instead of a command building a path from an empty root. Every command resolves
// the store before anything inside it, so the store is the variable they name.
func TestCommandsReportAnUnresolvableEnvironment(t *testing.T) {
	want := "XDG_DATA_HOME"
	switch runtime.GOOS {
	case "windows":
		want = "LOCALAPPDATA"
	case "darwin":
		want = "HOME"
	}

	cases := []struct {
		name string
		run  func() error
	}{
		{name: "apply", run: func() error { return ApplyCommand{}.Execute() }},
		{name: "add", run: func() error { return AddCommand{path: ".gitconfig"}.Execute() }},
		{name: "copy", run: func() error { return CopyCommand{path: ".gitconfig"}.Execute() }},
		{name: "edit", run: func() error { return EditCommand{}.Execute() }},
		{name: "restore", run: func() error { return RestoreCommand{}.Execute() }},
		{name: "status", run: func() error { return StatusCommand{}.Execute() }},
		{name: "diff", run: func() error { return DiffCommand{}.Execute() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, variable := range []string{"HOME", "USERPROFILE", "XDG_DATA_HOME", "LOCALAPPDATA"} {
				t.Setenv(variable, "")
			}

			err := tc.run()
			if err == nil {
				t.Fatalf("%s() = nil, want an error when the environment cannot be resolved", tc.name)
			}
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s() error = %q, want it to name `%s`", tc.name, err, want)
			}
		})
	}
}
