// SPDX-License-Identifier: ISC

package git

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestConfig checks effective reads and repository-local writes.
func TestConfig(t *testing.T) {
	dir := t.TempDir()
	global := filepath.Join(dir, "global")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if err := os.WriteFile(global, []byte("[nostr]\nrelay = wss://global.example\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	ctx := t.Context()
	if err := Init(ctx, ""); err != nil {
		t.Fatal(err)
	}
	const key = "nostr.relay"
	if err := ConfigSet(ctx, key, "wss://local.example"); err != nil {
		t.Fatal(err)
	}
	if got, err := ConfigGetAll(ctx, key); err != nil || !slices.Equal(got, []string{"wss://global.example", "wss://local.example"}) {
		t.Fatalf("relay values = %q, %v", got, err)
	}
	if got, err := ConfigGet(ctx, key); err != nil || got != "wss://local.example" {
		t.Fatalf("effective relay = %q, %v", got, err)
	}
	if got, err := ConfigGet(ctx, "test.empty"); err != nil || got != "" {
		t.Fatalf("missing value = %q, %v", got, err)
	}
	if err := ConfigSet(ctx, "test.empty", ""); err != nil {
		t.Fatal(err)
	}
	if got, err := ConfigGet(ctx, "test.empty"); err != nil || got != "" {
		t.Fatalf("empty value = %q, %v", got, err)
	}
	if got, err := ConfigGetAll(ctx, "test.empty"); err != nil || !slices.Equal(got, []string{""}) {
		t.Fatalf("empty value list = %q, %v", got, err)
	}
}
