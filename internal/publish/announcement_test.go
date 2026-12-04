// SPDX-License-Identifier: ISC

package publish

import (
	"context"
	"slices"
	"testing"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

func TestAnnouncementRelays(t *testing.T) {
	const advertised = "wss://advertised.example"
	const configured = "wss://configured.example"
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	selected := relay.NewClient(pool, []string{configured}, nil)
	client := announcementPublisher{Client: selected, t: t, want: []string{advertised, configured}}
	repo := nip34.Repository{
		ID:     "project",
		Relays: []string{advertised},
	}
	repo.Event.Tags = nostr.Tags{{"d", "project"}, {"relays", advertised}, {"custom", "preserved"}}
	if err := Announcement(t.Context(), client, nil, repo); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repo.Relays, []string{advertised}) || !slices.Equal(selected.URLs(), []string{configured}) {
		t.Fatal("publication modified its input relay lists")
	}
}

type announcementPublisher struct {
	relay.Client
	t    *testing.T
	want []string
}

func (p announcementPublisher) WithRelays(relays []string) relay.Client {
	p.Client = p.Client.WithRelays(relays)
	return p
}

func (p announcementPublisher) Publish(_ context.Context, _ nostr.Signer, event nostr.Event) (nostr.Event, []string, error) {
	p.t.Helper()
	if !slices.Equal(p.URLs(), p.want) {
		p.t.Fatalf("publication relays = %v, want %v", p.URLs(), p.want)
	}
	if !slices.Equal(event.Tags.Find("relays"), nostr.Tag{"relays", p.want[0], p.want[1]}) {
		p.t.Fatalf("announcement tags = %v", event.Tags)
	}
	if !slices.Equal(event.Tags.Find("custom"), nostr.Tag{"custom", "preserved"}) {
		p.t.Fatal("unrelated tag was lost")
	}
	// Simulate a relay failing after its URL was included in the signed event.
	p.RemoveRelay(p.want[0])
	return event, p.URLs(), nil
}
