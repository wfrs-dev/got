package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const previewTruncationMarker = "\n\n... [Truncated file for preview] ..."

// writePreviewFile seeds a file the preview reads and returns its path.
func writePreviewFile(t *testing.T, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("seeding preview file: %v", err)
	}

	return path
}

// A preview shows a short file whole, with no claim that anything was cut.
func TestBuildPreviewLeavesShortFileWithoutTruncationMarker(t *testing.T) {
	path := writePreviewFile(t, "line one\nline two\n")

	got := buildPreview(path, 80, 1)
	want := "line one\nline two\n"
	if got != want {
		t.Errorf("buildPreview() = %q, want the whole file as %q", got, want)
	}
}

// A file longer than the sample keeps exactly the sample and says it was cut.
func TestBuildPreviewMarksTheTruncatedSample(t *testing.T) {
	content := strings.Repeat("a", maxPreviewBytes+10)
	path := writePreviewFile(t, content)

	got := buildPreview(path, 80, 1)
	if want := len(content[:maxPreviewBytes]) + len(previewTruncationMarker); len(got) != want {
		t.Errorf("preview length = %d, want %d: the sample plus the marker", len(got), want)
	}
	if !strings.HasSuffix(got, previewTruncationMarker) {
		t.Errorf("preview does not end with the truncation marker %q", previewTruncationMarker)
	}
	if body := strings.TrimSuffix(got, previewTruncationMarker); body != content[:maxPreviewBytes] {
		t.Errorf("preview body length = %d, want the first %d bytes of the file", len(body), maxPreviewBytes)
	}
}

// A file that fits the sample exactly was not truncated, so it must not claim to be.
func TestBuildPreviewDoesNotMarkFileThatFitsTheSampleExactly(t *testing.T) {
	content := strings.Repeat("b", maxPreviewBytes)
	path := writePreviewFile(t, content)

	got := buildPreview(path, 80, 1)
	if strings.Contains(got, "Truncated file for preview") {
		t.Errorf("preview of a %d-byte file carries the truncation marker, want it only when bytes were cut",
			maxPreviewBytes)
	}
	if got != content {
		t.Errorf("preview length = %d, want the whole %d-byte file", len(got), len(content))
	}
}

// Cancelling the finder is not a failure, and it must not start an editor on an
// empty path: the selection decides, so the opener is not reached at all.
func TestOpenSelectionDoesNothingWithoutASelection(t *testing.T) {
	opened := 0
	open := func(string) error { opened++; return nil }

	if err := openSelection("", open); err != nil {
		t.Fatalf("openSelection(cancelled) = %v, want nil", err)
	}
	if opened != 0 {
		t.Errorf("openSelection(cancelled) started the editor %d time(s), want 0", opened)
	}
}

// A selection opens exactly the file that was chosen.
func TestOpenSelectionOpensTheChosenFile(t *testing.T) {
	var got []string
	open := func(path string) error { got = append(got, path); return nil }

	if err := openSelection("/store/.vimrc", open); err != nil {
		t.Fatalf("openSelection(chosen file) = %v, want nil", err)
	}
	if len(got) != 1 || got[0] != "/store/.vimrc" {
		t.Errorf("opened %v, want exactly [/store/.vimrc]", got)
	}
}

// A store with nothing to edit says so instead of opening an editor on nothing.
func TestSelectFileRefusesAnEmptyStore(t *testing.T) {
	dir := t.TempDir()

	if _, err := selectFile(dir); err == nil {
		t.Fatal("selectFile(empty store) = nil, want an error naming the store")
	} else if !strings.Contains(err.Error(), "no files") {
		t.Errorf("error = %q, want it to say the store has no files to edit", err)
	}
}
