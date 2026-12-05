//go:build windows

package winidentity

import (
	"os"
	"path/filepath"
	"runtime"
)

// Run is opt-in and creates its own disposable fixture. It does not inspect
// existing Git projects, take durable reservations, or launch Git or a service.
func Run() (res Result, err error) {
	if runtime.GOARCH != "amd64" {
		return res, ErrPlatform
	}
	root, e := os.MkdirTemp("", "gas-winidentity-")
	if e != nil {
		return res, ErrIdentity
	}
	defer func() {
		if os.RemoveAll(root) != nil && err == nil {
			err = ErrIdentity
		}
	}()
	a := filepath.Join(root, "repo space \u00e1", ".git")
	b := filepath.Join(root, "another", ".git")
	for _, p := range []string{a, b} {
		if os.MkdirAll(p, 0700) != nil {
			return res, ErrIdentity
		}
	}
	file := filepath.Join(root, "file.txt")
	if os.WriteFile(file, []byte("synthetic fixture"), 0600) != nil {
		return res, ErrIdentity
	}
	first, e := inspectDirectory(a)
	if e != nil {
		return res, e
	}
	second, e := inspectDirectory(a)
	if e != nil {
		return res, e
	}
	other, e := inspectDirectory(b)
	if e != nil {
		return res, e
	}
	_, missing := inspectDirectory(filepath.Join(root, "missing"))
	_, regular := inspectDirectory(file)
	res = Result{"native_windows_disposable_fixture_only", first == second, first != other, missing != nil, regular != nil}
	if !res.SameDirectory || !res.SeparateDirectories || !res.MissingRejected || !res.RegularFileRejected {
		return res, ErrIdentity
	}
	return res, nil
}
