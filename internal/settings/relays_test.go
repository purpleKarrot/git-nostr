// SPDX-License-Identifier: ISC

package settings

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"chorse.dev/walter"
)

// TestRelays verifies global Git relay loading.
func TestRelays(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	config := filepath.Join(dir, "gitconfig")
	repo, err := walter.At(dir, walter.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	want := []string{"wss://relay.example", "ws://localhost:8080"}
	for _, tc := range []struct {
		config string
		want   []string
		bad    bool
	}{
		{"[nostr]\nrelay = wss://relay.example\nrelay = ws://localhost:8080\n", want, false},
		{"[nostr]\nrelay = https://relay.example\n", nil, true},
		{"[nostr]\nrelay =\n", nil, true},
		{"", nil, false},
	} {
		if err := os.WriteFile(config, []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := Relays(ctx, repo)
		if (err != nil) != tc.bad || !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("Relays for %q = %v, %v; want %v", tc.config, got, err, tc.want)
		}
	}
}
