// SPDX-License-Identifier: ISC

// Package git accesses repositories through the installed Git executable.
package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// Init initializes a Git repository in dir.
func Init(ctx context.Context, dir string) error {
	_, err := run(ctx, dir, "init")
	return err
}

// CheckoutNewBranch creates and checks out a branch at an exact commit.
func CheckoutNewBranch(ctx context.Context, branch, commit string) error {
	_, err := run(ctx, "", "checkout", "--no-track", "-b", branch, commit, "--")
	return err
}

// ResolveCommit resolves a revision to its commit ID.
func ResolveCommit(ctx context.Context, ref string) (string, error) {
	out, err := run(ctx, "", "rev-parse", "--verify", "--end-of-options", ref+"^{commit}")
	return trimLine(out), err
}

// HasCommit reports whether the object database contains the commit.
func HasCommit(ctx context.Context, commit string) (bool, error) {
	if !IsObjectID(commit) {
		return false, nil
	}
	object := commit + "^{commit}"
	cmd := exec.CommandContext(ctx, "git", "cat-file", "--batch-check=%(objecttype)")
	cmd.Stdin = strings.NewReader(object + "\n")
	out, err := gitOutput(cmd)
	if err != nil {
		return false, err
	}
	switch trimLine(out) {
	case "commit":
		return true, nil
	case object + " missing":
		return false, nil
	default:
		return false, fmt.Errorf("unexpected Git object type for %s: %q", commit, trimLine(out))
	}
}

// IsAncestor reports whether one commit is reachable from the other.
func IsAncestor(ctx context.Context, ancestor, descendant string) (bool, error) {
	_, err := run(ctx, "", "merge-base", "--is-ancestor", ancestor, descendant)
	if status, ok := errors.AsType[*exec.ExitError](err); ok && status.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// CommonDir returns the absolute path to the repository's shared Git metadata.
func CommonDir(ctx context.Context, dir string) (string, error) {
	out, err := run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return trimLine(out), err
}

// Remotes lists the configured remote names.
func Remotes(ctx context.Context, dir string) ([]string, error) {
	out, err := run(ctx, dir, "remote")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(trimLine(out), "\n"), nil
}

// AddRemote adds a named remote with the given URL.
func AddRemote(ctx context.Context, dir, remote, url string) error {
	_, err := run(ctx, dir, "remote", "add", "--", remote, url)
	return err
}

// RenameRemote renames a remote and updates its tracking configuration.
func RenameRemote(ctx context.Context, dir, oldName, newName string) error {
	_, err := run(ctx, dir, "remote", "rename", "--", oldName, newName)
	return err
}

// RemoteURL returns the effective fetch URL of a configured remote.
func RemoteURL(ctx context.Context, dir, remote string) (string, error) {
	out, err := run(ctx, dir, "remote", "get-url", "--", remote)
	return trimLine(out), err
}

// LookupRemoteURL returns the effective fetch URL, if the remote exists.
func LookupRemoteURL(ctx context.Context, remote string) (string, bool, error) {
	remotes, err := Remotes(ctx, "")
	if err != nil {
		return "", false, err
	}
	if !slices.Contains(remotes, remote) {
		return "", false, nil
	}
	url, err := RemoteURL(ctx, "", remote)
	return url, err == nil, err
}

// RemoteURLs returns all effective fetch or push URLs for a configured remote.
func RemoteURLs(ctx context.Context, remote string, push bool) ([]string, error) {
	args := []string{"remote", "get-url", "--all"}
	if push {
		args = append(args, "--push")
	}
	out, err := run(ctx, "", append(args, "--", remote)...)
	if err != nil {
		return nil, err
	}
	return strings.Split(trimLine(out), "\n"), nil
}

// Ref describes a branch or tag and its upstream, if configured.
type Ref struct {
	// Name is the full ref name, including its namespace.
	Name string
	// ObjectID identifies the object the ref points to.
	ObjectID string
	// Upstream is the full tracking ref, or empty when none is configured.
	Upstream string
}

// CurrentBranchTip returns the checked-out branch and its commit ID and subject.
func CurrentBranchTip(ctx context.Context) (branch, id, subject string, err error) {
	ref, err := run(ctx, "", "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return "", "", "", fmt.Errorf("read current branch (a checked-out branch is required): %w", err)
	}
	branch, ok := strings.CutPrefix(trimLine(ref), "refs/heads/")
	if !ok {
		return "", "", "", fmt.Errorf("HEAD does not point to a local branch")
	}
	out, err := run(ctx, "", "show", "-s", "--no-notes", "--no-show-signature", "--no-color",
		"--format=%H%x00%s", trimLine(ref), "--")
	if err != nil {
		return "", "", "", fmt.Errorf("read tip of branch %s: %w", branch, err)
	}
	id, subject, _ = strings.Cut(trimLine(out), "\x00")
	return branch, id, subject, nil
}

// Refs lists local branches and tags. Annotated tags retain their tag object IDs.
func Refs(ctx context.Context, dir string) ([]Ref, error) {
	out, err := run(ctx, dir, "for-each-ref",
		"--format=%(refname)%09%(objectname)%09%(upstream)", "refs/heads", "refs/tags")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var refs []Ref
	for line := range strings.SplitSeq(trimLine(out), "\n") {
		name, fields, _ := strings.Cut(line, "\t")
		objectID, upstream, _ := strings.Cut(fields, "\t")
		refs = append(refs, Ref{Name: name, ObjectID: objectID, Upstream: upstream})
	}
	return refs, nil
}

func run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	return gitOutput(cmd)
}

func gitOutput(cmd *exec.Cmd) ([]byte, error) {
	cmd.Stderr = os.Stderr
	return cmd.Output()
}

func trimLine(out []byte) string {
	return strings.TrimSuffix(string(out), "\n")
}
