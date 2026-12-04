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

const revisionCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func TestRevision(t *testing.T) {
	pointer := nip19.EncodeNevent(nostr.ID{1}, []string{"wss://pr.example"}, nostr.ZeroPK)
	got, err := Revision(t.Context(), pointer, revisionClient{})
	if err != nil || got.EventID != (nostr.ID{1}) || got.BranchName != "topic" ||
		got.Revision.Commit != revisionCommit || !slices.Equal(got.Revision.CloneURLs, []string{"https://git.example/revision"}) {
		t.Fatalf("Revision = %+v, %v", got, err)
	}
}

func TestGitURLPinsRevision(t *testing.T) {
	pointer := nip19.EncodeNevent(nostr.ID{3}, []string{"wss://update.example"}, nostr.ZeroPK)
	got, err := GitURL(t.Context(), "nostr://"+pointer, revisionClient{exact: true})
	if err != nil || !got.ReadOnly || got.Commit != revisionCommit ||
		!slices.Equal(got.Clone, []string{"https://git.example/pinned"}) {
		t.Fatalf("GitURL = %+v, %v", got, err)
	}
}

type revisionClient struct {
	exact bool
	hints []string
}

func (c revisionClient) WithRelays(hints []string) relay.Client {
	c.hints = slices.Concat(hints, c.hints)
	return c
}

func (c revisionClient) FetchEvent(_ context.Context, id nostr.ID) (nostr.Event, error) {
	if c.exact && id == (nostr.ID{3}) && slices.Equal(c.hints, []string{"wss://update.example"}) {
		return nostr.Event{ID: id, Kind: nostr.KindGitPullRequestUpdate, PubKey: fixtureRepositoryOwner, Tags: nostr.Tags{
			{"a", "30617:" + fixtureRepositoryOwner.Hex() + ":project"},
			{"E", (nostr.ID{1}).Hex(), "wss://root.example"},
			{"P", (nostr.PubKey{2}).Hex()},
			{"c", revisionCommit}, {"clone", "https://git.example/pinned"},
		}}, nil
	}
	if id != (nostr.ID{1}) || (c.exact && !slices.Equal(c.hints, []string{"wss://root.example", "wss://update.example"})) {
		return nostr.Event{}, errors.New("unexpected event lookup")
	}
	return nostr.Event{ID: id, Kind: nostr.KindGitPullRequest, PubKey: nostr.PubKey{2},
		Tags: nostr.Tags{{"a", "30617:" + fixtureRepositoryOwner.Hex() + ":project", "wss://target.example"}, {"branch-name", "topic"}}}, nil
}

func (c revisionClient) Fetch(_ context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	if c.exact {
		return nil, errors.New("exact revision unexpectedly queried other events")
	}
	if !slices.Equal(c.hints, []string{"wss://target.example", "wss://pr.example"}) {
		return nil, errors.New("revision lookup lost relay hints")
	}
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

func (revisionClient) RemoveRelay(string) {}

func (revisionClient) URLs() []string {
	panic("unexpected URLs call")
}

func (revisionClient) Publish(context.Context, nostr.Signer, nostr.Event) (nostr.Event, []string, error) {
	panic("unexpected Publish call")
}
