package command

import (
	"path/filepath"
	"strings"
	"testing"
)

// These are the report texts the binary at commit 4def2a5 printed for the store
// and home seeded by seedReportSandbox, captured from that binary in an isolated
// home with its paths normalized. In a working environment S5 keeps them
// byte-identical, so the store resolution refactor cannot change what a user sees.
const (
	statusGolden = `create      <HOME>/.config/nvim/init.lua  <- .config/nvim/init.lua
overwrite   <HOME>/.gitconfig  <- .gitconfig
identical   <HOME>/.zshrc  <- .zshrc
3 file(s): 1 to create, 1 to overwrite, 1 unchanged
`
	diffGolden = "create      <HOME>/.config/nvim/init.lua  <- .config/nvim/init.lua\n" +
		"overwrite   <HOME>/.gitconfig  <- .gitconfig\n" +
		"\n" +
		"2 file(s) would change\n" +
		"run `got diff --git` to see the repository's own uncommitted changes with `git diff`\n"
)

// seedReportSandbox fills the sandbox with the store and the home the goldens were
// captured from: one entry to create, one to overwrite, one already identical.
func seedReportSandbox(t *testing.T) (home string) {
	t.Helper()

	home, appDir := sandbox(t)

	writeHomeFile(t, appDir, ".gitconfig", "new\n")
	writeHomeFile(t, appDir, ".zshrc", "same\n")
	writeHomeFile(t, appDir, filepath.Join(".config", "nvim", "init.lua"), "nvim\n")

	writeHomeFile(t, home, ".gitconfig", "old\n")
	writeHomeFile(t, home, ".zshrc", "same\n")

	return home
}

// S5: a working environment reports exactly what it reported before.
func TestReportsStayIdenticalInAWorkingEnvironment(t *testing.T) {
	cases := []struct {
		name   string
		golden string
		run    func() error
	}{
		{name: "status", golden: statusGolden, run: func() error { return StatusCommand{}.Execute() }},
		{name: "diff", golden: diffGolden, run: func() error { return DiffCommand{}.Execute() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := seedReportSandbox(t)

			var runErr error
			out := captureStdout(t, func() { runErr = tc.run() })
			if runErr != nil {
				t.Fatalf("%s returned error: %v", tc.name, runErr)
			}

			got := strings.ReplaceAll(out, home, "<HOME>")
			if got != tc.golden {
				t.Errorf("%s report changed:\n--- got ---\n%s--- want ---\n%s", tc.name, got, tc.golden)
			}
		})
	}
}
