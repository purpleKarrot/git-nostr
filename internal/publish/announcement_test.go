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
	const previous = "wss://previous.example"
	const hint = "wss://hint.example"
	const configured = "wss://configured.example"
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	selected := relay.NewClient(pool, []string{previous, hint, configured}, nil)
	client := announcementPublisher{
		Client: selected,
		t:      t,
		want:   []string{advertised, previous, hint, configured},
		relays: []string{advertised},
	}
	repo := nip34.Repository{
		ID:     "project",
		Relays: []string{advertised},
	}
	repo.Event.Tags = nostr.Tags{{"d", "project"}, {"relays", previous}, {"custom", "preserved"}}
	if err := Announcement(t.Context(), client, nil, repo); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repo.Relays, []string{advertised}) || !slices.Equal(selected.URLs(), []string{previous, hint, configured}) {
		t.Fatal("publication modified its input relay lists")
	}
}

type announcementPublisher struct {
	relay.Client
	t      *testing.T
	want   []string
	relays []string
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
	if !slices.Equal(event.Tags.Find("relays"), append(nostr.Tag{"relays"}, p.relays...)) {
		p.t.Fatalf("announcement tags = %v", event.Tags)
	}
	if !slices.Equal(event.Tags.Find("custom"), nostr.Tag{"custom", "preserved"}) {
		p.t.Fatal("unrelated tag was lost")
	}
	// Simulate a relay failing after its URL was included in the signed event.
	p.RemoveRelay(p.want[0])
	return event, p.URLs(), nil
}
