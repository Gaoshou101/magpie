package gui

import (
	"path/filepath"
	"testing"
)

// A Windows export's "Saved to" line gives the whole path: the ~ a shell
// reads is not a place Explorer opens there (raclen, #6809). macOS and
// Linux keep the short form, and the paths the GUI reads back keep it on
// Windows too (a certificate's CertPath, #5928).
func TestSessionExportSavedPath(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	p := filepath.Join(h, "Downloads", "magpie-session-codex-4.md")
	if got := savedPath("windows", p); got != p {
		t.Errorf("Windows export shows %q, want the whole path %q", got, p)
	}
	if got, want := savedPath("darwin", p), tilde(p); got != want || got == p {
		t.Errorf("macOS export shows %q, want %q", got, want)
	}
	if got, want := savedPath("linux", p), tilde(p); got != want || got == p {
		t.Errorf("Linux export shows %q, want %q", got, want)
	}
}
