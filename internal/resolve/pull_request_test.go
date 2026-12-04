// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

func TestPullRequest(t *testing.T) {
	pointer := nip19.EncodeNevent(nostr.ID{1}, []string{"wss://pr.example"}, nostr.ZeroPK)
	client := pullRequestClient{}
	pr, err := PullRequest(t.Context(), pointer, client)
	if err != nil || pr.EventID != (nostr.ID{1}) || pr.Address.Identifier != "project" ||
		pr.Address.PublicKey != fixtureRepositoryOwner || pr.Repository.ID != "" {
		t.Fatalf("PullRequest = %+v, %v", pr, err)
	}
	if _, err := pr.CheckUpdate(t.Context(), nostr.PubKey{3}, client); err == nil ||
		!strings.Contains(err.Error(), "may not update") {
		t.Fatalf("CheckUpdate for unrelated signer = %v", err)
	}
	if _, err := pr.CheckUpdate(t.Context(), fixtureRepositoryOwner, client); err == nil ||
		!strings.Contains(err.Error(), "may not update") {
		t.Fatalf("CheckUpdate for owner of closed PR = %v", err)
	}
}

type pullRequestClient struct {
	hints []string
}

func (c pullRequestClient) WithRelays(hints []string) relay.Client {
	c.hints = slices.Concat(hints, c.hints)
	return c
}

func (c pullRequestClient) FetchEvent(context.Context, nostr.ID) (nostr.Event, error) {
	if !slices.Equal(c.hints, []string{"wss://pr.example"}) {
		return nostr.Event{}, errors.New("unexpected PR relay hints")
	}
	return nostr.Event{
		ID:     nostr.ID{1},
		Kind:   nostr.KindGitPullRequest,
		PubKey: nostr.PubKey{2},
		Tags:   nostr.Tags{{"a", "30617:" + fixtureRepositoryOwner.Hex() + ":project", "wss://target.example"}},
	}, nil
}

func (c pullRequestClient) Fetch(_ context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	if !slices.Equal(c.hints, []string{"wss://target.example", "wss://pr.example"}) {
		return nil, errors.New("PR lookup lost relay hints")
	}
	id := (nostr.ID{1}).Hex()
	if slices.Contains(filter.Tags["e"], id) {
		return []nostr.Event{
			{
				Kind:   nostr.KindStatusClosed,
				PubKey: fixtureRepositoryOwner,
				Tags:   nostr.Tags{{"e", id, "", "root"}},
			},
		}, nil
	}
	return nil, nil
}

func (pullRequestClient) RemoveRelay(string) {}

func (c pullRequestClient) URLs() []string {
	return slices.Clone(c.hints)
}

func (pullRequestClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
