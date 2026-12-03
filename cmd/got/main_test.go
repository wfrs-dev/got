package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"

	"github.com/wfrs-dev/got/internal/command"
)

// captureStdout runs fn while collecting everything written to os.Stdout, so a
// test can prove a failure never lands there.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("creating stdout pipe: %v", err)
	}

	saved := os.Stdout
	os.Stdout = writer

	done := make(chan string, 1)
	go func() {
		data, _ := io.ReadAll(reader)
		done <- string(data)
	}()

	fn()

	os.Stdout = saved
	if err := writer.Close(); err != nil {
		t.Fatalf("closing stdout pipe: %v", err)
	}

	return <-done
}

// exitCode owns both the exit status and the stream a failure is written to:
// 0 for success, 1 for a command's own failure, 2 for a usage error.
func TestExitCodeReportsFailuresOnStderrOnly(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantCode   int
		wantStderr string
	}{
		{
			name:       "success",
			err:        nil,
			wantCode:   0,
			wantStderr: "",
		},
		{
			name:       "command failure",
			err:        errors.New("can't find User app dir: AppDir is empty"),
			wantCode:   1,
			wantStderr: "can't find User app dir: AppDir is empty\n",
		},
		{
			name:       "unknown command",
			err:        &command.UsageError{Message: `command "bogus" not found`},
			wantCode:   2,
			wantStderr: "command \"bogus\" not found\n",
		},
		{
			name:       "missing command",
			err:        &command.UsageError{Message: "no command given; try `got --help`"},
			wantCode:   2,
			wantStderr: "no command given; try `got --help`\n",
		},
		{
			name:       "wrapped usage error",
			err:        fmt.Errorf("parsing: %w", &command.UsageError{Message: "no command given; try `got --help`"}),
			wantCode:   2,
			wantStderr: "parsing: no command given; try `got --help`\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stderr bytes.Buffer

			stdout := captureStdout(t, func() {
				if got := exitCode(tc.err, &stderr); got != tc.wantCode {
					t.Errorf("exitCode(%v) = %d, want %d", tc.err, got, tc.wantCode)
				}
			})

			if got := stderr.String(); got != tc.wantStderr {
				t.Errorf("stderr = %q, want %q", got, tc.wantStderr)
			}
			if stdout != "" {
				t.Errorf("stdout = %q, want a failure never written to stdout", stdout)
			}
		})
	}
}
