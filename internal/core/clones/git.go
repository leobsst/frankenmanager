package clones

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/leobsst/frankenmanager/internal/command"
	"github.com/leobsst/frankenmanager/internal/i18n"
)

// git runs the Git of this machine, as the user: their hooks and their
// configuration apply.
type git struct{ run command.Runner }

// gitError is a Git command that failed, with what Git says.
type gitError struct{ msg string }

func (e *gitError) Error() string { return i18n.Tf("Git refused the operation: %s", e.msg) }

// out runs Git in dir and returns its output.
func (g git) out(ctx context.Context, dir string, args ...string) (string, error) {
	res, err := g.run.Run(ctx, command.Cmd{Name: "git", Args: append([]string{"-C", dir}, args...)})
	if err != nil {
		return "", i18n.Errorf("Failed to run %s: %w", "git", err)
	}
	if !res.OK() {
		msg := strings.TrimSpace(string(res.Stderr))
		if msg == "" {
			msg = strings.TrimSpace(string(res.Stdout))
		}
		return "", &gitError{msg}
	}
	return string(res.Stdout), nil
}

// ok runs Git in dir and reports whether it succeeds.
func (g git) ok(ctx context.Context, dir string, args ...string) bool {
	_, err := g.out(ctx, dir, args...)
	return err == nil
}

// repository returns the top directory of the working tree that holds dir,
// and the Git directory its repository shares between its worktrees: it
// stays when a worktree is removed, dir being one or not.
func (g git) repository(ctx context.Context, dir string) (top, gitDir string, err error) {
	out, err := g.out(ctx, dir, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return "", "", err
	}
	top, gitDir, ok := strings.Cut(strings.ReplaceAll(strings.TrimSpace(out), "\r\n", "\n"), "\n")
	if !ok {
		return "", "", &gitError{strings.TrimSpace(out)}
	}
	return filepath.FromSlash(top), filepath.FromSlash(gitDir), nil
}

// branch is the branch of a new worktree.
type branch struct {
	name string
	// start is the commit it is created at, "" for an existing branch
	start string
	// track makes it follow start, a remote branch of the same name
	track bool
}

// resolveBranch returns how to check out name: the local branch of that name,
// otherwise the one of a remote, otherwise a new one at from ("" for the
// current commit of dir).
func (g git) resolveBranch(ctx context.Context, dir, name, from string) (branch, error) {
	if !g.ok(ctx, dir, "check-ref-format", "--branch", name) {
		return branch{}, i18n.Errorf("Invalid branch name: %s", name)
	}
	if g.ok(ctx, dir, "show-ref", "--verify", "--quiet", "refs/heads/"+name) {
		if from != "" {
			return branch{}, i18n.Errorf("The branch '%s' already exists: --from only applies to a new one.", name)
		}
		return branch{name: name}, nil
	}
	if from != "" {
		if !g.ok(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", from+"^{commit}") {
			return branch{}, i18n.Errorf("'%s' is not a commit, a branch or a tag of the repository.", from)
		}
		return branch{name: name, start: from}, nil
	}
	if out, err := g.out(ctx, dir, "for-each-ref", "--format=%(refname:short)", "refs/remotes/*/"+name); err == nil {
		if remotes := strings.Fields(out); len(remotes) == 1 {
			return branch{name: name, start: remotes[0], track: true}, nil
		}
	}
	if !g.ok(ctx, dir, "rev-parse", "--verify", "--quiet", "HEAD^{commit}") {
		return branch{}, i18n.NewError("The repository has no commit yet: there is nothing to clone.")
	}
	return branch{name: name, start: "HEAD"}, nil
}

// addWorktree checks out b in path, a new directory. A branch created from
// another one does not track it: its upstream is its own.
func (g git) addWorktree(ctx context.Context, dir, path string, b branch) error {
	args := []string{"worktree", "add"}
	switch {
	case b.start == "":
		args = append(args, path, b.name)
	case b.track:
		args = append(args, "--track", "-b", b.name, path, b.start)
	default:
		args = append(args, "--no-track", "-b", b.name, path, b.start)
	}
	_, err := g.out(ctx, dir, args...)
	return err
}

// removeWorktree deletes a worktree. Without force, Git refuses when it has
// changes or untracked files.
func (g git) removeWorktree(ctx context.Context, gitDir, path string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	_, err := g.out(ctx, gitDir, append(args, path)...)
	return err
}

// untracked returns the files Git does not track, ignored or not, relative to
// dir. A directory with no tracked file at all (vendor/, node_modules/) is
// left out, with what it holds.
func (g git) untracked(ctx context.Context, dir string) ([]string, error) {
	out, err := g.out(ctx, dir, "ls-files", "-z", "--others", "--directory")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" && !strings.HasSuffix(f, "/") {
			files = append(files, f)
		}
	}
	return files, nil
}

// changes returns the files of a worktree that are not committed: the
// untracked ones, the ignored ones left out, and the others.
func (g git) changes(ctx context.Context, path string) (untracked, modified []string, err error) {
	out, err := g.out(ctx, path, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all")
	if err != nil {
		return nil, nil, err
	}
	for _, f := range strings.Split(out, "\x00") {
		if name, ok := strings.CutPrefix(f, "?? "); ok {
			untracked = append(untracked, name)
		} else if len(f) > 3 {
			modified = append(modified, f[3:])
		}
	}
	return untracked, modified, nil
}

// onlyHere reports whether the current commit of a worktree is in no branch
// nor tag: it would be lost with the worktree.
func (g git) onlyHere(ctx context.Context, path string) (bool, error) {
	out, err := g.out(ctx, path, "rev-list", "--count", "HEAD", "--not", "--branches", "--remotes", "--tags")
	return strings.TrimSpace(out) != "0", err
}
