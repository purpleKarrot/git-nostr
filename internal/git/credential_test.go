// SPDX-License-Identifier: ISC

package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestCredential verifies user-scoped storage across repositories, including explicit Git directory overrides.
func TestCredential(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "gitconfig")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("CREDENTIAL_TEST_STORE", filepath.Join(dir, "credentials"))
	t.Setenv("CREDENTIAL_TEST_MARKER", filepath.Join(dir, "local-helper-ran"))
	if err := os.WriteFile(global, []byte(`[credential]
	helper = "!git credential-store --file \"$CREDENTIAL_TEST_STORE\""
`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	first, second := t.TempDir(), t.TempDir()
	for _, repo := range []string{first, second} {
		t.Chdir(repo)
		if err := Init(ctx, ""); err != nil {
			t.Fatal(err)
		}
		if err := ConfigSet(ctx, "credential.helper", `!f() { touch "$CREDENTIAL_TEST_MARKER"; }; f`); err != nil {
			t.Fatal(err)
		}
	}

	const url = "https://api.github.com/git-nostr.dev"
	const username = "test-client"
	const password = "test-token"
	t.Chdir(first)
	if err := SaveCredential(ctx, url, username, password); err != nil {
		t.Fatal(err)
	}
	t.Chdir(second)
	t.Setenv("GIT_DIR", filepath.Join(second, ".git"))
	t.Setenv("GIT_COMMON_DIR", filepath.Join(second, ".git"))
	t.Setenv("GIT_WORK_TREE", second)
	saved, err := LookupCredential(ctx, url, username)
	if err != nil || saved == nil || *saved != password {
		t.Fatalf("cross-repository credential lookup failed: %v", err)
	}
	saved, err = LookupCredential(ctx, url+"/other", username)
	if saved != nil || err != nil {
		t.Fatalf("expected a miss for a different path: %v", err)
	}
	if _, err := os.Stat(os.Getenv("CREDENTIAL_TEST_MARKER")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("repository credential helper was invoked or its marker was inaccessible")
	}
}

// TestCredentialErrors checks rejected values, retention failures, cancellation and a failing Git process.
func TestCredentialErrors(t *testing.T) {
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	global := filepath.Join(t.TempDir(), "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	const url = "https://example.invalid"
	ctx := t.Context()
	for _, password := range []string{"", missingCredential, "bad\nfield", "bad\rfield", "bad\x00field"} {
		if err := SaveCredential(ctx, url, "user", password); err == nil || err.Error() != "invalid credential password" {
			t.Fatal("expected invalid credential password")
		}
	}
	if err := SaveCredential(ctx, url, "user", "test-token"); err == nil || err.Error() != "Git credential helper did not retain the credential" {
		t.Fatalf("expected retention failure: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := LookupCredential(canceled, url, "user"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation: %v", err)
	}
	if err := os.WriteFile(global, []byte("[invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if saved, err := LookupCredential(ctx, url, "user"); err == nil || saved != nil {
		t.Fatal("expected failed Git process to return an error")
	}
}
