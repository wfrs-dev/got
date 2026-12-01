package tui

import (
	"os"
	"testing"
)

// unsetColorEnv removes NO_COLOR for the duration of the test.
func unsetColorEnv(t *testing.T) {
	t.Helper()

	old, had := os.LookupEnv("NO_COLOR")
	if err := os.Unsetenv("NO_COLOR"); err != nil {
		t.Fatalf("Unsetenv() error = %v", err)
	}

	t.Cleanup(func() {
		if had {
			_ = os.Setenv("NO_COLOR", old)
		}
	})
}

func TestColorizeEmitsEscapeSequences(t *testing.T) {
	unsetColorEnv(t)

	if got, want := Colorize("<reset>hi</>"), "\033[0mhi\033[0m"; got != want {
		t.Fatalf("Colorize() = %q, want %q", got, want)
	}
}

func TestColorizeStripsTagsWhenNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "1")

	if got, want := Colorize("<reset>hi</>"), "hi"; got != want {
		t.Fatalf("Colorize() = %q, want %q", got, want)
	}
}

func TestColorizeSupportsBackgroundTags(t *testing.T) {
	unsetColorEnv(t)

	for _, tc := range []struct {
		tag  string
		want string
	}{
		{"bgRed", "\033[41mhi\033[0m"},
		{"bgBlack", "\033[40mhi\033[0m"},
		{"bgBrightCyan", "\033[106mhi\033[0m"},
	} {
		if got := Colorize("<" + tc.tag + ">hi</>"); got != tc.want {
			t.Errorf("Colorize(<%s>hi</>) = %q, want %q", tc.tag, got, tc.want)
		}
	}
}

func TestColorizeSupportsBrightForegroundTags(t *testing.T) {
	unsetColorEnv(t)

	if got, want := Colorize("<brightBlue>hi</>"), "\033[94mhi\033[0m"; got != want {
		t.Errorf("Colorize(<brightBlue>hi</>) = %q, want %q", got, want)
	}
}

func TestColorizeCombinesTags(t *testing.T) {
	unsetColorEnv(t)

	if got, want := Colorize("<bold+underline>hi</>"), "\033[1m\033[4mhi\033[0m"; got != want {
		t.Errorf("Colorize(<bold+underline>hi</>) = %q, want %q", got, want)
	}
}

func TestColorizeIsCaseInsensitive(t *testing.T) {
	unsetColorEnv(t)

	if got, want := Colorize("<BGRED>hi</>"), "\033[41mhi\033[0m"; got != want {
		t.Errorf("Colorize(<BGRED>hi</>) = %q, want %q", got, want)
	}
}
