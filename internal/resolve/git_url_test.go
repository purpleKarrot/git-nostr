// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"slices"
	"testing"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

func TestGitURL(t *testing.T) {
	url := "nostr://" + nip19.EncodeNevent(nostr.ID{1}, []string{"wss://archive.example"}, nostr.ZeroPK)
	got, err := GitURL(t.Context(), url, &gitURLClient{})
	if err != nil || !got.ReadOnly || got.Upstream != "xyz" ||
		!slices.Equal(got.Clone, []string{"https://git.example/project"}) {
		t.Fatalf("GitURL = %+v, %v", got, err)
	}
}

type gitURLClient struct {
	hints []string
}

func (c *gitURLClient) WithRelays(hints []string) relay.Client {
	c.hints = hints
	return c
}

func (c *gitURLClient) FetchEvent(_ context.Context, id nostr.ID) (nostr.Event, error) {
	if id != (nostr.ID{1}) || !slices.Equal(c.hints, []string{"wss://archive.example"}) {
		return nostr.Event{}, errors.New("unexpected event lookup")
	}
	return nostr.Event{
		ID:   id,
		Kind: nostr.KindRepositoryAnnouncement,
		Tags: nostr.Tags{
			{"d", "project"},
			{"clone", "https://git.example/project"},
			{"u", "xyz"},
		},
	}, nil
}

func (*gitURLClient) RemoveRelay(string) {}

func (*gitURLClient) URLs() []string {
	panic("unexpected URLs call")
}

func (*gitURLClient) Fetch(context.Context, nostr.Filter) ([]nostr.Event, error) {
	panic("unexpected Fetch call")
}

func (*gitURLClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
