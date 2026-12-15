// SPDX-License-Identifier: ISC

package main

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/settings"
)

func TestHelperRepository(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "global"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_ALLOW_PROTOCOL", "file:nostr")

	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSuffix(string(out), "\n")
	}

	worktree := filepath.Join(root, "worktree")
	linked := filepath.Join(root, "linked tree")
	bare := filepath.Join(root, "bare.git")
	host := filepath.Join(root, "host.git")
	git(root, "init", "-b", "main", worktree)
	git(root, "init", "--bare", bare)
	git(root, "init", "--bare", host)
	git(worktree, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
		"-c", "commit.gpgSign=false", "commit", "--allow-empty", "-m", "first")
	git(worktree, "worktree", "add", "-b", "linked", linked)
	linkedGitDir := git(linked, "rev-parse", "--absolute-git-dir")
	git(worktree, "-c", "user.name=Test", "-c", "user.email=test@example.invalid",
		"-c", "commit.gpgSign=false", "commit", "--allow-empty", "-m", "second")
	tip := git(worktree, "rev-parse", "HEAD")
	git(worktree, "push", host, "HEAD:refs/heads/main")
	git(worktree, "config", "--local", "nostr.relay", "wss://worktree.example")
	git(bare, "config", "--local", "nostr.relay", "wss://bare.example")
	git(worktree, "config", "--local", "url.../host.git.insteadOf", "https://host.example/")

	for _, tc := range []struct {
		name, cwd, gitDir, branch, relay string
	}{
		{name: "worktree", cwd: worktree, gitDir: ".git", branch: "refs/heads/main", relay: "wss://worktree.example"},
		{name: "linked worktree", cwd: linked, gitDir: linkedGitDir, branch: "refs/heads/linked", relay: "wss://worktree.example"},
		{name: "explicit gitfile", cwd: root, gitDir: filepath.Join("linked tree", ".git"), branch: "refs/heads/linked", relay: "wss://worktree.example"},
		{name: "bare repository", cwd: worktree, gitDir: bare, relay: "wss://bare.example"},
		{name: "no repository", cwd: root},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(tc.cwd)
			t.Setenv("GIT_DIR", tc.gitDir)
			repo, err := helperRepository(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			if tc.relay != "" {
				want = []string{tc.relay}
			}
			if got, err := settings.Relays(t.Context(), repo); err != nil || !slices.Equal(got, want) {
				t.Fatalf("Relays = %v, %v; want %v", got, err, want)
			}
			if tc.branch != "" {
				commit, err := repo.ResolveCommit(t.Context(), "HEAD")
				branchTip, branchErr := repo.ResolveCommit(t.Context(), tc.branch)
				if err != nil || branchErr != nil || commit != branchTip {
					t.Fatalf("HEAD = %s, %v; want %s = %s, %v", commit, err, tc.branch, branchTip, branchErr)
				}
			}
			endpoint := host
			if tc.cwd == linked || tc.gitDir == ".git" {
				endpoint = "https://host.example/"
			}
			if _, _, err := discoverRemoteRefs(t.Context(), repo, []string{endpoint}); err != nil {
				t.Fatal(err)
			}
			if tc.gitDir == bare {
				var out bytes.Buffer
				tr := transport{repo: repo, endpoint: host, source: &resolve.GitSource{}, out: &out}
				if err := fetchObjects(t.Context(), &tr, []string{tip + " refs/heads/main"}); err != nil {
					t.Fatal(err)
				}
				if ok, err := repo.HasCommit(t.Context(), tip); !ok || err != nil || out.String() != "\n" {
					t.Fatalf("fetch result = %t, %v, %q", ok, err, out.String())
				}
			}
		})
	}
}
