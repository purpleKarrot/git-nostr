// SPDX-License-Identifier: ISC

package metadata

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

const emptyDocument = "name = \"\"\ndescription = \"\"\nweb = []\nclone = []\nrelays = []\nupstream = \"\"\nhashtags = []\n"

func TestEditEmptyFields(t *testing.T) {
	t.Setenv("GIT_EDITOR", `sh -c 'cp "$1" "$METADATA_CAPTURE"' editor`)
	capture := filepath.Join(t.TempDir(), "initial.toml")
	t.Setenv("METADATA_CAPTURE", capture)
	if _, err := edit(t, nip34.Repository{}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(capture)
	instructions, fields, ok := strings.Cut(string(got), "\n\n")
	if err != nil || !ok || !strings.HasPrefix(instructions, "# ") || fields != emptyDocument {
		t.Fatalf("editor buffer = %q, %v", got, err)
	}
}

func TestEditRepository(t *testing.T) {
	t.Setenv("GIT_EDITOR", `sh -c 'cat "$METADATA_REPLACEMENT" > "$1"' editor`)
	replacement := filepath.Join(t.TempDir(), "changed.toml")
	t.Setenv("METADATA_REPLACEMENT", replacement)
	if err := os.WriteFile(replacement, []byte(`name = "New name"
description = """
First line
Second line"""
web = []
clone = ["https://example.org/repo", "git@example.org:repo"]
relays = ["wss://retained.example", "wss://new.example"]
upstream = "upstream"
hashtags = ["git", "nostr"]
`), 0600); err != nil {
		t.Fatal(err)
	}

	initial := nip34.Repository{
		ID: "project", Name: "Old name", Web: []string{"https://old.example.org"},
		Relays: []string{"wss://old.example", "wss://retained.example"},
		Event:  nostr.Event{Tags: nostr.Tags{{"d", "project"}, {"t", "old"}, {"u", "upstream"}}},
	}
	got, err := edit(t, initial)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != initial.ID || got.Name != "New name" || got.Description != "First line\nSecond line" || len(got.Web) != 0 ||
		!slices.Equal(got.Clone, []string{"https://example.org/repo", "git@example.org:repo"}) ||
		!slices.Equal(got.Relays, []string{"wss://retained.example", "wss://new.example"}) {
		t.Fatalf("edited repository = %+v", got)
	}
	want := nostr.Tags{{"d", "project"}, {"u", "upstream"}, {"t", "git"}, {"t", "nostr"}}
	if !slices.EqualFunc(got.Tags, want, slices.Equal) {
		t.Fatalf("edited tags = %v, want %v", got.Tags, want)
	}
	if !slices.Equal(initial.Relays, []string{"wss://old.example", "wss://retained.example"}) {
		t.Fatalf("input relays changed to %v", initial.Relays)
	}
	if !slices.Equal(initial.Tags[1], nostr.Tag{"t", "old"}) {
		t.Fatalf("input tags changed to %v", initial.Tags)
	}
	t.Setenv("GIT_EDITOR", ":")
	again, err := edit(t, got)
	if err != nil || again.Description != got.Description || !slices.Equal(again.Clone, got.Clone) ||
		!slices.Equal(again.Relays, got.Relays) || !slices.EqualFunc(again.Tags, got.Tags, slices.Equal) {
		t.Fatalf("unchanged metadata = %+v, %v", again, err)
	}
}

func TestEditClearRelays(t *testing.T) {
	t.Setenv("GIT_EDITOR", `sh -c 'printf "%s" "$METADATA_REPLACEMENT" > "$1"' editor`)
	t.Setenv("METADATA_REPLACEMENT", emptyDocument)
	initial := nip34.Repository{Relays: []string{"wss://old.example"}}
	got, err := edit(t, initial)
	if err != nil || len(got.Relays) != 0 {
		t.Fatalf("edited relays = %v, %v", got.Relays, err)
	}
}

func TestEditInvalidMetadata(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content string
		want    string
	}{
		{"malformed", emptyDocument + "bad = [", "invalid repository metadata"},
		{"unknown key", emptyDocument + "typo = []\n", `unknown field "typo"`},
		{"missing key", strings.Replace(emptyDocument, "hashtags = []\n", "", 1), `missing field "hashtags"`},
		{"missing relays", strings.Replace(emptyDocument, "relays = []\n", "", 1), `missing field "relays"`},
		{"invalid relay", strings.Replace(emptyDocument, "relays = []", `relays = ["https://example.org"]`, 1), "invalid relay URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			t.Setenv("GIT_EDITOR", `sh -c 'printf "%s" "$METADATA_REPLACEMENT" > "$1"' editor`)
			t.Setenv("METADATA_REPLACEMENT", tc.content)

			_, err := edit(t, nip34.Repository{})
			files, globErr := filepath.Glob(filepath.Join(dir, "git-nostr.dev-*.toml"))
			if globErr != nil || len(files) != 1 {
				t.Fatalf("saved files = %v, %v", files, globErr)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), files[0]) {
				t.Fatalf("Edit returned %v, want %q and recovery path", err, tc.want)
			}
			got, err := os.ReadFile(files[0])
			if err != nil || string(got) != tc.content {
				t.Fatalf("saved edit = %q, %v", got, err)
			}
		})
	}
}

func TestEditEditorFailure(t *testing.T) {
	t.Setenv("GIT_EDITOR", "false")
	if _, err := edit(t, nip34.Repository{}); err == nil || !strings.Contains(err.Error(), "run Git editor") {
		t.Fatalf("Edit returned %v, want editor failure", err)
	}
}

func TestEditUpstream(t *testing.T) {
	initial := nip34.Repository{Event: nostr.Event{Tags: nostr.Tags{{"u", "https://old.example/repo", "wss://relay.example"}, {"custom", "value"}}}}
	t.Setenv("GIT_EDITOR", ":")
	got, err := edit(t, initial)
	if err != nil || !slices.EqualFunc(got.Tags, initial.Tags, slices.Equal) {
		t.Fatalf("unchanged upstream = %v, %v", got.Tags, err)
	}
	t.Setenv("GIT_EDITOR", `sh -c 'printf "%s" "$METADATA_REPLACEMENT" > "$1"' editor`)
	for _, value := range []string{"https://new.example/repo", ""} {
		t.Setenv("METADATA_REPLACEMENT", strings.Replace(emptyDocument, `upstream = ""`, `upstream = "`+value+`"`, 1))
		got, err := edit(t, initial)
		want := nostr.Tags{{"custom", "value"}}
		if value != "" {
			want = append(want, nostr.Tag{"u", value})
		}
		if err != nil || !slices.EqualFunc(got.Tags, want, slices.Equal) {
			t.Fatalf("edited upstream = %v, %v; want %v", got.Tags, err, want)
		}
	}
}

func TestEditUpstreamVerbatim(t *testing.T) {
	const target = "nostr://npub1purple8xs539qf6w60tcvav3dqmxc6suhhquctdm944qa9zvmv4s9majf8/relay.example/git-nostr"
	t.Setenv("GIT_EDITOR", `sh -c 'printf "%s" "$METADATA_REPLACEMENT" > "$1"' editor`)
	t.Setenv("METADATA_REPLACEMENT", strings.Replace(emptyDocument, `upstream = ""`, `upstream = "`+target+`"`, 1))
	got, err := edit(t, nip34.Repository{})
	want := nostr.Tag{"u", target}
	if err != nil || !slices.Equal(got.Tags.Find("u"), want) {
		t.Fatalf("upstream = %v, %v; want %v", got.Tags, err, want)
	}
}

func edit(t *testing.T, initial nip34.Repository) (nip34.Repository, error) {
	t.Helper()
	repo, err := walter.At(t.TempDir(), walter.Options{Interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	return Edit(t.Context(), repo, initial)
}
