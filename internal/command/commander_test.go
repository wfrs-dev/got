package command

import (
	"errors"
	"os"
	"testing"

	"github.com/integrii/flaggy"
)

// stubCommand stands in for a real command so Run's dispatch can be exercised
// without parsing arguments or touching the filesystem.
type stubCommand struct {
	used bool
	err  error
}

func (c *stubCommand) Setup() *flaggy.Subcommand { return nil }

func (c *stubCommand) Execute() error { return c.err }

func (c *stubCommand) IsUsed() bool { return c.used }

// withArgs swaps os.Args for the duration of a test, which is the only way Run
// can be told what the user typed.
func withArgs(t *testing.T, args ...string) {
	t.Helper()

	saved := os.Args
	os.Args = args
	t.Cleanup(func() { os.Args = saved })
}

// An unknown subcommand is a usage error, and its message names what was typed.
func TestRunReportsUnknownCommandAsUsageError(t *testing.T) {
	withArgs(t, "got", "bogus")

	err := (&Application{}).Run()
	if err == nil {
		t.Fatal("Run() with an unknown subcommand = nil, want a usage error")
	}

	var usage *UsageError
	if !errors.As(err, &usage) {
		t.Errorf("Run() error = %v (%T), want a *UsageError", err, err)
	}
	if want := `command "bogus" not found`; err.Error() != want {
		t.Errorf("Run() error message = %q, want %q", err.Error(), want)
	}
}

// A bare invocation is a usage error too, with a message that says no command ran.
func TestRunReportsMissingCommandAsUsageError(t *testing.T) {
	withArgs(t, "got")

	err := (&Application{}).Run()
	if err == nil {
		t.Fatal("Run() without arguments = nil, want a usage error")
	}

	var usage *UsageError
	if !errors.As(err, &usage) {
		t.Errorf("Run() error = %v (%T), want a *UsageError", err, err)
	}
	if want := "no command given; try `got --help`"; err.Error() != want {
		t.Errorf("Run() error message = %q, want %q", err.Error(), want)
	}
}

// A command that ran and failed is a failure, not a usage error: main must be
// able to tell the two apart.
func TestRunReturnsCommandFailureUntouched(t *testing.T) {
	boom := errors.New("can't find User app dir: AppDir is empty")
	app := &Application{commands: []Commander{&stubCommand{used: true, err: boom}}}

	err := app.Run()
	if !errors.Is(err, boom) {
		t.Fatalf("Run() error = %v, want the command's own error %v", err, boom)
	}

	var usage *UsageError
	if errors.As(err, &usage) {
		t.Errorf("Run() error = %v, want it not to be a *UsageError", err)
	}
}

// A command that succeeds leaves Run with nothing to report.
func TestRunReturnsNilWhenACommandSucceeds(t *testing.T) {
	app := &Application{commands: []Commander{&stubCommand{used: true}}}

	if err := app.Run(); err != nil {
		t.Errorf("Run() with a successful command = %v, want nil", err)
	}
}
