// Package lab proves Git primitives ONLY in fresh synthetic repositories.
// No user paths, Git arguments, credentials, or repository configuration enter it.
package lab

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const gitPath = "/usr/bin/git"
const ref = "refs/gitautosync/checkpoints/lab"
const zero = "0000000000000000000000000000000000000000"

var oid = regexp.MustCompile(`^[0-9a-f]{40}$`)

type Result struct {
	GitVersion               string `json:"git_version"`
	Level                    string `json:"evidence_level"`
	MainUnchanged            bool   `json:"main_unchanged"`
	IndexUnchanged           bool   `json:"index_unchanged"`
	WorktreeUnchanged        bool   `json:"worktree_unchanged"`
	StagedPreserved          bool   `json:"staged_preserved"`
	CheckpointVerified       bool   `json:"checkpoint_verified"`
	StaleCASRejected         bool   `json:"stale_cas_rejected"`
	WorktreeIdentityVerified bool   `json:"worktree_identity_verified"`
	Checkpoint               string `json:"checkpoint"`
	Capture                  string `json:"capture"`
}

type repo struct{ root, path, home, hooks, template string }

func create() (*repo, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		return nil, errors.New("lab not authorized on this platform")
	}
	if i, e := os.Stat(gitPath); e != nil || !i.Mode().IsRegular() {
		return nil, errors.New("fixed lab Git executable unavailable")
	}
	root, e := os.MkdirTemp("", "gas-synthetic-")
	if e != nil {
		return nil, errors.New("cannot create isolated lab")
	}
	r := &repo{root: root, path: filepath.Join(root, "repo space"), home: filepath.Join(root, "home"), hooks: filepath.Join(root, "hooks"), template: filepath.Join(root, "template")}
	for _, p := range []string{r.path, r.home, r.hooks, r.template} {
		if os.Mkdir(p, 0700) != nil {
			os.RemoveAll(root)
			return nil, errors.New("cannot prepare isolated lab")
		}
	}
	return r, nil
}

// Only call with internal fixed commands and validated object IDs. A private
// config/home and environment suppress inherited Git overrides and credentials.
// Context deadline bounds the direct child; this is not hostile-process containment.
func (r *repo) git(index string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := r.command(ctx, index, args...)
	// No output from Git errors is propagated; the fixture has bounded known inputs.
	out, e := cmd.Output()
	if e != nil {
		return "", fmt.Errorf("synthetic git %s failed", args[0])
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

// command creates a hermetic Git invocation; the normal lab denies all transport.
func (r *repo) command(ctx context.Context, index string, args ...string) *exec.Cmd {
	base := []string{"-c", "core.hooksPath=" + r.hooks, "-c", "protocol.allow=never", "-c", "credential.helper=", "-c", "core.autocrlf=false", "-c", "core.fsmonitor=false", "-c", "gc.auto=0", "-c", "commit.gpgSign=false", "-c", "user.name=GitAutoSync Lab", "-c", "user.email=lab@example.invalid"}
	cmd := exec.CommandContext(ctx, gitPath, append(base, args...)...)
	cmd.Dir = r.path
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "HOME=" + r.home, "XDG_CONFIG_HOME=" + r.home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "GIT_AUTHOR_DATE=2026-12-05T00:00:00Z", "GIT_COMMITTER_DATE=2026-12-05T00:00:00Z"}
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	return cmd
}
func (r *repo) file(name, value string) error {
	return os.WriteFile(filepath.Join(r.path, name), []byte(value), 0600)
}
func (r *repo) id(index string, args ...string) (string, error) {
	s, e := r.git(index, args...)
	if e != nil {
		return "", e
	}
	if !oid.MatchString(s) {
		return "", errors.New("invalid object ID")
	}
	return s, nil
}

func Run() (res Result, err error) {
	r, e := create()
	if e != nil {
		return res, e
	}
	defer func() {
		if e := os.RemoveAll(r.root); e != nil && err == nil {
			err = errors.New("lab cleanup failed")
		}
	}()
	res.Level = "INTEGRACION_LOCAL"
	res.Capture = "synthetic_fixture_only_not_live_snapshot"
	if res.GitVersion, e = r.git("", "--version"); e != nil {
		return res, e
	}
	if _, e = r.git("", "init", "--object-format=sha1", "--initial-branch=main", "--template="+r.template); e != nil {
		return res, e
	}
	if e = r.file("staged.txt", "base staged\n"); e != nil {
		return res, e
	}
	if e = r.file("cambios.txt", "base\n"); e != nil {
		return res, e
	}
	if _, e = r.git("", "add", "--", "staged.txt", "cambios.txt"); e != nil {
		return res, e
	}
	if _, e = r.git("", "commit", "-m", "synthetic base"); e != nil {
		return res, e
	}
	head, e := r.id("", "rev-parse", "HEAD")
	if e != nil {
		return res, e
	}
	if e = r.file("staged.txt", "staged only\n"); e != nil {
		return res, e
	}
	if _, e = r.git("", "add", "--", "staged.txt"); e != nil {
		return res, e
	}
	if e = r.file("staged.txt", "unstaged change\n"); e != nil {
		return res, e
	}
	if e = r.file("cambios.txt", "checkpoint contents\n"); e != nil {
		return res, e
	}
	if e = r.file("nuevo.txt", "new fixture\n"); e != nil {
		return res, e
	}
	idx := filepath.Join(r.path, ".git", "index")
	before, e := os.ReadFile(idx)
	if e != nil {
		return res, e
	}
	private := filepath.Join(r.root, "checkpoint.index")
	if _, e = r.git(private, "read-tree", head); e != nil {
		return res, e
	}
	if _, e = r.git(private, "add", "--", "staged.txt", "cambios.txt", "nuevo.txt"); e != nil {
		return res, e
	}
	tree, e := r.id(private, "write-tree")
	if e != nil {
		return res, e
	}
	commit, e := r.id(private, "commit-tree", tree, "-p", head, "-m", "synthetic checkpoint")
	if e != nil {
		return res, e
	}
	if _, e = r.git("", "update-ref", ref, commit, zero); e != nil {
		return res, e
	}
	check, e := r.id("", "rev-parse", ref)
	if e != nil {
		return res, e
	}
	parent, e := r.id("", "rev-parse", ref+"^")
	if e != nil {
		return res, e
	}
	contents, e := r.git("", "show", ref+":cambios.txt")
	if e != nil {
		return res, e
	}
	added, e := r.git("", "show", ref+":nuevo.txt")
	if e != nil {
		return res, e
	}
	snapStaged, e := r.git("", "show", ref+":staged.txt")
	if e != nil {
		return res, e
	}
	res.Checkpoint = check
	res.CheckpointVerified = check == commit && parent == head && contents == "checkpoint contents" && added == "new fixture" && snapStaged == "unstaged change"
	// A stale expected-zero must not replace the existing private ref.
	_, staleErr := r.git("", "update-ref", ref, head, zero)
	current, e := r.id("", "rev-parse", ref)
	if e != nil {
		return res, e
	}
	res.StaleCASRejected = staleErr != nil && current == commit
	afterHead, e := r.id("", "rev-parse", "HEAD")
	if e != nil {
		return res, e
	}
	branch, e := r.git("", "symbolic-ref", "HEAD")
	if e != nil {
		return res, e
	}
	res.MainUnchanged = afterHead == head && branch == "refs/heads/main"
	after, e := os.ReadFile(idx)
	if e != nil {
		return res, e
	}
	res.IndexUnchanged = sha256.Sum256(before) == sha256.Sum256(after)
	staged, e := r.git("", "show", ":staged.txt")
	if e != nil {
		return res, e
	}
	res.StagedPreserved = staged == "staged only"
	res.WorktreeUnchanged = true
	for name, want := range map[string]string{"staged.txt": "unstaged change\n", "cambios.txt": "checkpoint contents\n", "nuevo.txt": "new fixture\n"} {
		b, e := os.ReadFile(filepath.Join(r.path, name))
		if e != nil || !bytes.Equal(b, []byte(want)) {
			res.WorktreeUnchanged = false
		}
	}
	// A linked worktree must identify the same common Git directory, but own index.
	linked := filepath.Join(r.root, "second worktree")
	if _, e = r.git("", "worktree", "add", "--detach", linked, head); e != nil {
		return res, e
	}
	first, e := r.paths()
	if e != nil {
		return res, e
	}
	r.path = linked
	second, e := r.paths()
	if e != nil {
		return res, e
	}
	res.WorktreeIdentityVerified = first.common == second.common && first.index != second.index
	if !res.MainUnchanged || !res.IndexUnchanged || !res.WorktreeUnchanged || !res.StagedPreserved || !res.CheckpointVerified || !res.StaleCASRejected || !res.WorktreeIdentityVerified {
		return res, errors.New("lab invariant failed")
	}
	return res, nil
}
