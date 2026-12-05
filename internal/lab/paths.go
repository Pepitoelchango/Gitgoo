package lab

import (
	"errors"
	"path/filepath"
	"strings"
)

type repoPaths struct{ common, index string }

// One invocation replaces two separate subprocesses. Limited to the current
// controlled fixtures; paths do not constitute secure Windows identity.
func (r *repo) paths() (repoPaths, error) {
	out, err := r.git("", "rev-parse", "--path-format=absolute", "--git-common-dir", "--git-path", "index")
	if err != nil {
		return repoPaths{}, err
	}
	return parsePaths(out)
}

func parsePaths(out string) (repoPaths, error) {
	parts := strings.Split(out, "\n")
	if len(parts) != 2 {
		return repoPaths{}, errors.New("ambiguous Git path observation")
	}
	for _, part := range parts {
		if !filepath.IsAbs(part) || strings.ContainsAny(part, "\r\x00") {
			return repoPaths{}, errors.New("invalid Git path observation")
		}
	}
	return repoPaths{filepath.Clean(parts[0]), filepath.Clean(parts[1])}, nil
}
