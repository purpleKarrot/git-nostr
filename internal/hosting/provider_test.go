// SPDX-License-Identifier: ISC

package hosting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"

	"git-nostr.dev/internal/relay"
)

func TestResolveUsesHostingSetting(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err := os.WriteFile(config, []byte("[nostr]\n    hosting = unknown\n"), 0600); err != nil {
		t.Fatal(err)
	}

	repo, err := walter.At(dir, walter.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resolve(t.Context(), repo, "", nil, nil)

	if err == nil || !strings.Contains(err.Error(), `unsupported hosting "unknown"`) {
		t.Fatalf("Resolve = %v, want unsupported hosting unknown", err)
	}
}

func TestResolveUsesOverride(t *testing.T) {
	_, err := Resolve(t.Context(), nil, "ssh", nil, nil)

	if err == nil || !strings.Contains(err.Error(), `unsupported hosting "ssh"`) {
		t.Fatalf("Resolve = %v, want unsupported hosting ssh", err)
	}
}

func testClient(t *testing.T) relay.Client {
	t.Helper()
	pool := nostr.NewPool()
	t.Cleanup(func() { pool.Close("test finished") })
	client := relay.NewClient(pool, []string{"wss://relay.example"}, nil)
	return client
}
