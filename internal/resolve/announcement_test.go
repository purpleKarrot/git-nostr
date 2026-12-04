// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"slices"
	"testing"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

const announcementRelay = "wss://relay.example"

func TestAnnouncement(t *testing.T) {
	address := nostr.EntityPointer{
		Kind:       nostr.KindRepositoryAnnouncement,
		PublicKey:  fixtureRepositoryOwner,
		Identifier: "project:fork",
		Relays:     []string{announcementRelay},
	}
	naddr := nip19.EncodePointer(address)
	for _, tc := range []struct {
		destination string
		hints       []string
	}{
		{naddr, address.Relays},
		{"nostr://" + naddr, address.Relays},
		{address.AsTagReference(), nil},
		{RepositoryURL(address), nil},
	} {
		t.Run(tc.destination, func(t *testing.T) {
			client := &announcementClient{}
			got, err := Announcement(t.Context(), tc.destination, client)
			if err != nil || got.Event.ID != (nostr.ID{1}) || got.Name != "current" {
				t.Fatalf("Announcement = %+v, %v", got, err)
			}
			if !slices.Equal(client.hints, tc.hints) {
				t.Fatalf("relay hints = %v, want %v", client.hints, tc.hints)
			}
		})
	}
}

func TestAnnouncementInvalidDestination(t *testing.T) {
	for _, destination := range []string{
		"upstream",
		"ssh://git.example/project.git", "nostr://invalid",
		"30618:" + fixtureRepositoryOwner.Hex() + ":project",
	} {
		if _, err := Announcement(t.Context(), destination, nil); err == nil {
			t.Errorf("Announcement accepted %q", destination)
		}
	}
}

type announcementClient struct {
	hints []string
}

func (c *announcementClient) WithRelays(hints []string) relay.Client {
	c.hints = hints
	return c
}

func (*announcementClient) Fetch(_ context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	if !slices.Equal(filter.Authors, []nostr.PubKey{fixtureRepositoryOwner}) ||
		!slices.Equal(filter.Kinds, []nostr.Kind{nostr.KindRepositoryAnnouncement}) ||
		!slices.Equal(filter.Tags["d"], []string{"project:fork"}) {
		return nil, nil
	}
	return []nostr.Event{
		{Kind: nostr.KindRepositoryAnnouncement, PubKey: fixtureRepositoryOwner, ID: nostr.ID{3}, CreatedAt: 1, Tags: nostr.Tags{{"d", "project:fork"}, {"name", "old"}}},
		{Kind: nostr.KindRepositoryAnnouncement, PubKey: fixtureRepositoryOwner, ID: nostr.ID{2}, CreatedAt: 2, Tags: nostr.Tags{{"d", "project:fork"}, {"name", "tie"}}},
		{Kind: nostr.KindRepositoryAnnouncement, PubKey: fixtureRepositoryOwner, ID: nostr.ID{1}, CreatedAt: 2, Tags: nostr.Tags{{"d", "project:fork"}, {"name", "current"}}},
		{Kind: nostr.KindRepositoryAnnouncement, PubKey: fixtureRepositoryOwner, ID: nostr.ID{4}, CreatedAt: 3, Tags: nostr.Tags{{"d", "project:fork"}, {"d", "duplicate"}}},
	}, nil
}

func (*announcementClient) RemoveRelay(string) {}

func (*announcementClient) URLs() []string {
	panic("unexpected URLs call")
}

func (*announcementClient) FetchEvent(context.Context, nostr.ID) (nostr.Event, error) {
	panic("unexpected FetchEvent call")
}

func (*announcementClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
