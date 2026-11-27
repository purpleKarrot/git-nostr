// SPDX-License-Identifier: ISC

package git

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestParseRemoteRefs checks symbolic HEAD, full object IDs, and peeled tags.
func TestParseRemoteRefs(t *testing.T) {
	sha1, sha256 := strings.Repeat("a", 40), strings.Repeat("b", 64)
	out := "ref: refs/heads/main\tHEAD\n" +
		sha1 + "\tHEAD\n" +
		sha1 + "\trefs/heads/main\n" +
		sha256 + "\trefs/tags/v1\n" +
		sha1 + "\trefs/tags/v1^{}\n" +
		"invalid\trefs/heads/invalid\n"
	want := []RemoteRef{
		{Name: "HEAD", Target: "refs/heads/main"},
		{Name: "HEAD", ID: sha1},
		{Name: "refs/heads/main", ID: sha1},
		{Name: "refs/tags/v1", ID: sha256},
		{Name: "refs/tags/v1^{}", ID: sha1},
	}
	if got := parseRemoteRefs([]byte(out)); !reflect.DeepEqual(got, want) {
		t.Fatalf("parseRemoteRefs = %+v, want %+v", got, want)
	}
}

// TestRepository exercises Git discovery, tracking, and refs in real repositories.
func TestRepository(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	initGit := gitRunner(t, dir)
	initGit("init", "-b", "main")
	ctx := context.Background()
	common, err := CommonDir(ctx, dir)
	if err != nil || common != filepath.Join(dir, ".git") {
		t.Fatalf("CommonDir = %q, %v", common, err)
	}
	if refs, err := Refs(ctx, dir); err != nil || len(refs) != 0 {
		t.Fatalf("empty repository Refs = %v, %v", refs, err)
	}

	bare := filepath.Join(dir, "remote repository.git")
	initGit("init", "--bare", bare)
	if got, err := CommonDir(ctx, bare); err != nil || got != bare {
		t.Fatalf("bare CommonDir = %q, %v", got, err)
	}

	initGit("-c", "user.name=Test", "-c", "user.email=test@example.invalid",
		"-c", "commit.gpgSign=false", "commit", "--allow-empty", "-m", "initial")
	initGit("tag", "--no-sign", "v1")
	initGit("remote", "add", "origin", bare)
	initGit("push", "-u", "origin", "main")
	linked := filepath.Join(t.TempDir(), "linked worktree")
	initGit("worktree", "add", "--detach", linked)

	if got, err := CommonDir(ctx, linked); err != nil || got != common {
		t.Fatalf("linked CommonDir = %q, %v", got, err)
	}
	if got, err := Remotes(ctx, linked); err != nil || !reflect.DeepEqual(got, []string{"origin"}) {
		t.Fatalf("Remotes = %v, %v", got, err)
	}
	if got, err := RemoteURL(ctx, linked, "origin"); err != nil || got != bare {
		t.Fatalf("RemoteURL = %q, %v", got, err)
	}
	id := initGit("rev-parse", "HEAD")
	want := []Ref{
		{Name: "refs/heads/main", ObjectID: id, Upstream: "refs/remotes/origin/main"},
		{Name: "refs/tags/v1", ObjectID: id},
	}
	if got, err := Refs(ctx, linked); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Refs = %#v, %v; want %#v", got, err, want)
	}
}

// TestDiscoveryError checks that Git's diagnostic is preserved.
func TestDiscoveryError(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	_, err := CommonDir(ctx, dir)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || !strings.Contains(err.Error(), strings.TrimSpace(string(exit.Stderr))) || len(exit.Stderr) == 0 {
		t.Fatalf("CommonDir outside a repository did not preserve Git's failure: %v", err)
	}
}

func gitRunner(t *testing.T, dir string) func(...string) string {
	t.Helper()
	return func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSuffix(string(out), "\n")
	}
}
