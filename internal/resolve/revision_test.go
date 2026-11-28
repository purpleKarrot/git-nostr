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

const revisionCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestRevision(t *testing.T) {
	pointer := nip19.EncodeNevent(nostr.ID{1}, nil, nostr.ZeroPK)
	got, err := Revision(t.Context(), pointer, revisionClient{})
	if err != nil || got.ID != (nostr.ID{1}) || got.BranchName != "topic" ||
		got.Commit != revisionCommit || !slices.Equal(got.Clone, []string{"https://git.example/revision"}) {
		t.Fatalf("Revision = %+v, %v", got, err)
	}
}

type revisionClient struct{}

func (c revisionClient) WithRelays([]string) relay.Client { return c }

func (revisionClient) FetchEvent(context.Context, nostr.ID) (nostr.Event, error) {
	return nostr.Event{ID: nostr.ID{1}, Kind: nostr.KindGitPullRequest, PubKey: nostr.PubKey{2},
		Tags: nostr.Tags{{"a", "30617:" + fixtureRepositoryOwner.Hex() + ":project"}, {"branch-name", "topic"}}}, nil
}

func (revisionClient) Fetch(_ context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	if !slices.Equal(filter.Kinds, []nostr.Kind{nostr.KindGitPullRequestUpdate}) ||
		!slices.Equal(filter.Tags["E"], []string{(nostr.ID{1}).Hex()}) {
		return nil, nil
	}
	current := nostr.Event{
		ID:        nostr.ID{2},
		Kind:      nostr.KindGitPullRequestUpdate,
		PubKey:    fixtureRepositoryOwner,
		CreatedAt: 2,
		Tags: nostr.Tags{
			{"a", "30617:" + fixtureRepositoryOwner.Hex() + ":project"},
			{"E", (nostr.ID{1}).Hex()},
			{"P", (nostr.PubKey{2}).Hex()},
			{"c", revisionCommit},
			{"clone", "https://git.example/revision"},
		},
	}
	newer := current
	newer.ID, newer.PubKey, newer.CreatedAt = nostr.ID{3}, nostr.PubKey{3}, 3
	newer.Tags = slices.Clone(current.Tags)
	newer.Tags[len(newer.Tags)-1] = nostr.Tag{"clone", "https://git.example/unauthorized"}
	return []nostr.Event{newer, current}, nil
}

func (revisionClient) URLs() []string {
	panic("unexpected URLs call")
}

func (revisionClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
