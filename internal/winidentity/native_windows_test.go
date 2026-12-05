//go:build windows

package winidentity

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A symlink is a reparse-point fixture. Creating it may be prohibited by
// local Windows policy; a skip is not evidence for junction rejection.
func TestNativeRejectReparsePoint(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(target, "child"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := inspectDirectory(target); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("Windows policy did not permit creation of the disposable directory symlink")
	}
	for _, p := range []string{link, filepath.Join(link, "child")} {
		if _, err := inspectDirectory(p); !errors.Is(err, ErrIdentity) {
			t.Fatal("reparse path not rejected")
		}
	}
}
