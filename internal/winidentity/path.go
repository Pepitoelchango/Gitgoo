// Package winidentity contains a Windows-first, read-only filesystem identity
// experiment. No user-supplied paths reach the CLI and no Git writer uses it.
package winidentity

import (
	"errors"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

var ErrPath = errors.New("unsupported Windows path for identity experiment")
var ErrIdentity = errors.New("filesystem identity could not be established")
var ErrPlatform = errors.New("native Windows identity experiment unavailable on this platform")

// parsePath admits a deliberately narrow, ordinary drive-absolute path. It
// does not normalize traversal or Windows aliases into an apparently safe
// spelling. The caller must still verify physical objects and trust boundaries.
// Long paths, UNC, volume GUID and device paths need independent adjudication.
func parsePath(path string) (string, []string, error) {
	if !utf8.ValidString(path) || len(path) < 4 || len(path) > 1024 || len(utf16.Encode([]rune(path))) > 259 {
		return "", nil, ErrPath
	}
	path = strings.ReplaceAll(path, "/", "\\")
	if path[1] != ':' || path[2] != '\\' || !((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) {
		return "", nil, ErrPath
	}
	root := strings.ToUpper(path[:1]) + ":\\"
	parts := strings.Split(path[3:], "\\")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") || len(utf16.Encode([]rune(part))) > 255 {
			return "", nil, ErrPath
		}
		for _, c := range part {
			if c < 32 || c == 127 || strings.ContainsRune(`<>:"|?*`, c) {
				return "", nil, ErrPath
			}
		}
		base := strings.TrimRight(strings.SplitN(part, ".", 2)[0], " ")
		base = strings.ToUpper(base)
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return "", nil, ErrPath
		}
		if strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT") {
			suffix := []rune(base[3:])
			if len(suffix) == 1 && strings.ContainsRune("0123456789\u00b9\u00b2\u00b3", suffix[0]) {
				return "", nil, ErrPath
			}
		}
	}
	return root, parts, nil
}
