// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"slices"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/repository"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// PR holds a pull request ID, its target repository address,
// and the repository announcement when one was found.
type PR struct {
	// EventID identifies the original pull request.
	EventID nostr.ID

	// Address identifies the PR's target repository.
	Address nostr.EntityPointer

	// Repository is the target announcement, or the zero value if unavailable.
	Repository   nip34.Repository
	state        *repository.Repository
	lookupRelays []string
}

// PullRequest resolves the nevent of an original PR and loads the
// target repository announcement. Lookups retain usable hints from the
// PR event pointer and target address in addition to the client's relays.
//
// If the announcement is absent, the returned target has an empty repository
// policy. Call [PR.CheckUpdate] to check whether a signer may
// publish a revision.
func PullRequest(ctx context.Context, nevent string, client relay.Client) (*PR, error) {
	root, reader, err := eventFromNevent(ctx, nevent, client)
	if err != nil {
		return nil, err
	}
	pr, err := newPullRequest(root)
	if err != nil {
		return nil, err
	}
	reader = reader.WithRelays(pr.Address.RelayHints())
	if err := fetchAndApply(ctx, pr.state, reader, pr.Address.AsFilter()); err != nil {
		return nil, err
	}
	pr.Repository, _ = pr.state.Announcement()
	pr.lookupRelays = reader.URLs()
	return pr, nil
}

func newPullRequest(root nostr.Event) (*PR, error) {
	if root.Kind != nostr.KindGitPullRequest {
		return nil, errors.New("expected an original pull request event")
	}
	address, err := repository.PullRequestTarget(root)
	if err != nil {
		return nil, err
	}
	state := repository.New(address.PublicKey, address.Identifier)
	if _, err := state.Apply(root); err != nil {
		return nil, err
	}
	return &PR{EventID: root.ID, Address: address, state: state}, nil
}

// CheckUpdate verifies that pubkey may update the PR. It reads status and
// revisions using the advertised repository relays, previous lookup hints
// and the client's relays.
//
// It returns the pull request with its current revision, if known.
func (pr *PR) CheckUpdate(ctx context.Context, pubkey nostr.PubKey, client relay.Client) (repository.PullRequest, error) {
	id := pr.EventID.Hex()
	reader := client.WithRelays(slices.Concat(pr.Repository.Relays, pr.lookupRelays))
	if err := fetchAndApply(ctx, pr.state, reader, nostr.Filter{
		Kinds: []nostr.Kind{nostr.KindStatusOpen, nostr.KindStatusApplied, nostr.KindStatusClosed, nostr.KindStatusDraft},
		Tags:  nostr.TagMap{"e": {id}},
	}); err != nil {
		return repository.PullRequest{}, err
	}
	if !pr.state.CanUpdatePR(pr.EventID, pubkey) {
		return repository.PullRequest{}, errors.New("signer may not update this pull request")
	}
	if err := pr.fetchRevisions(ctx, reader); err != nil {
		return repository.PullRequest{}, err
	}
	return pr.state.PullRequests()[pr.EventID], nil
}

func (pr *PR) fetchRevisions(ctx context.Context, reader relay.Client) error {
	return fetchAndApply(ctx, pr.state, reader, nostr.Filter{
		Kinds: []nostr.Kind{nostr.KindGitPullRequestUpdate},
		Tags:  nostr.TagMap{"E": {pr.EventID.Hex()}},
	})
}
