// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"slices"
	"strings"
	"testing"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

func TestPullRequest(t *testing.T) {
	pointer := nip19.EncodeNevent(nostr.ID{1}, nil, nostr.ZeroPK)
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

type pullRequestClient struct{}

func (c pullRequestClient) WithRelays([]string) relay.Client { return c }

func (pullRequestClient) FetchEvent(context.Context, nostr.ID) (nostr.Event, error) {
	return nostr.Event{
		ID:     nostr.ID{1},
		Kind:   nostr.KindGitPullRequest,
		PubKey: nostr.PubKey{2},
		Tags:   nostr.Tags{{"a", "30617:" + fixtureRepositoryOwner.Hex() + ":project"}},
	}, nil
}

func (pullRequestClient) Fetch(_ context.Context, filter nostr.Filter) ([]nostr.Event, error) {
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

func (pullRequestClient) URLs() []string {
	panic("unexpected URLs call")
}

func (pullRequestClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
