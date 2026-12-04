// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"slices"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"git-nostr.dev/internal/relay"
)

func TestPatchSeries(t *testing.T) {
	tip := nip19.EncodeNevent(nostr.ID{2}, []string{"wss://tip.example"}, nostr.ZeroPK)
	got, err := PatchSeries(t.Context(), tip, &patchSeriesClient{})
	if err != nil || !slices.Equal(got, []string{"first patch", "second patch"}) {
		t.Fatalf("PatchSeries = %v, %v", got, err)
	}
}

type patchSeriesClient struct {
	hints []string
}

func (c *patchSeriesClient) WithRelays(hints []string) relay.Client {
	return &patchSeriesClient{hints: slices.Concat(hints, c.hints)}
}

func (c *patchSeriesClient) FetchEvent(_ context.Context, id nostr.ID) (nostr.Event, error) {
	address := "30617:" + fixtureRepositoryOwner.Hex() + ":project"
	event := nostr.Event{ID: id, PubKey: nostr.PubKey{2}, Kind: nostr.KindPatch, Tags: nostr.Tags{{"a", address}}}
	switch {
	case id == (nostr.ID{2}) && slices.Equal(c.hints, []string{"wss://tip.example"}):
		event.Content = "second patch"
		event.Tags = append(event.Tags, nostr.Tag{"e", (nostr.ID{1}).Hex(), "wss://root.example", "reply"})
	case id == (nostr.ID{1}) && slices.Equal(c.hints, []string{"wss://root.example", "wss://tip.example"}):
		event.Content = "first patch"
		event.Tags = append(event.Tags, nostr.Tag{"t", "root"})
	default:
		return nostr.Event{}, errors.New("patch unavailable")
	}
	return event, nil
}

func (*patchSeriesClient) RemoveRelay(string) {}

func (*patchSeriesClient) URLs() []string {
	panic("unexpected URLs call")
}

func (*patchSeriesClient) Fetch(context.Context, nostr.Filter) ([]nostr.Event, error) {
	panic("unexpected Fetch call")
}

func (*patchSeriesClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
