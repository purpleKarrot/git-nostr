// SPDX-License-Identifier: ISC

package resolve

import (
	"bytes"
	"context"
	"errors"
	"slices"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// PR holds the original verified pull request, its repository address,
// and the repository announcement when one was found.
type PR struct {
	// Root is the verified original pull request event.
	Root nostr.Event

	// Address identifies the PR's target repository.
	Address nostr.EntityPointer

	// Repository is the target announcement, or the zero value if unavailable.
	Repository nip34.Repository
}

// PullRequest resolves the nevent of an original PR and loads the
// target repository announcement. Each lookup uses the reference's usable
// relay hints, with the client's relays as fallback.
//
// If the announcement is absent, the returned target has an empty repository
// policy. Call [PR.CheckUpdate] to check whether a signer may
// publish a revision.
func PullRequest(ctx context.Context, nevent string, client relay.Client) (*PR, error) {
	root, err := eventFromNevent(ctx, nevent, client)
	if err != nil {
		return nil, err
	}
	address, err := pullRequestAddress(root)
	if err != nil {
		return nil, err
	}
	repo, err := AnnouncementAtAddress(ctx, address, client)
	if err != nil && !errors.Is(err, ErrAnnouncementNotFound) {
		return nil, err
	}
	return &PR{Root: root, Address: address, Repository: repo}, nil
}

// CheckUpdate verifies that pubkey may revise the PR and that its latest
// authorized status permits an update. It reads status and revisions using
// the repository address's usable hints, with the client's relays as fallback.
//
// If checkTip is supplied, it receives the latest eligible Git tip, which may
// be the original PR tip. Lookup, tip validation, and callback errors are
// returned to the caller. On success, CheckUpdate returns the timestamp of
// the newest eligible revision, or zero if no revision was found.
func (pr *PR) CheckUpdate(ctx context.Context, pubkey nostr.PubKey, client relay.Client, checkTip func(PullRequestTip) error) (nostr.Timestamp, error) {
	if !pr.mayRevise(pubkey) {
		return 0, errors.New("signer is not authorized to update the PR")
	}
	id := pr.Root.ID.Hex()
	statusKinds := []nostr.Kind{
		nostr.KindStatusOpen,
		nostr.KindStatusApplied,
		nostr.KindStatusClosed,
		nostr.KindStatusDraft,
	}
	reader := client.WithRelays(pr.Address.Relays)
	statuses, err := reader.Fetch(ctx, nostr.Filter{
		Kinds: statusKinds,
		Tags:  nostr.TagMap{"e": {id}},
	})
	if err != nil {
		return 0, err
	}
	status := pr.latestStatus(statuses)
	if status == nostr.KindStatusApplied || status == nostr.KindStatusClosed {
		return 0, errors.New("PR is closed or applied")
	}

	newest, tip, err := pr.latestRevision(ctx, reader)
	if err != nil {
		return 0, err
	}
	if checkTip != nil {
		if newest == nil {
			tip, err = parseTip(pr.Root)
			if err != nil {
				return 0, err
			}
		}
		if err := checkTip(tip); err != nil {
			return 0, err
		}
	}
	if newest != nil {
		return newest.CreatedAt, nil
	}
	return 0, nil
}

func (pr *PR) latestRevision(ctx context.Context, reader relay.Client) (*nostr.Event, PullRequestTip, error) {
	events, err := reader.Fetch(ctx, nostr.Filter{
		Kinds: []nostr.Kind{nostr.KindGitPullRequestUpdate},
		Tags:  nostr.TagMap{"E": {pr.Root.ID.Hex()}},
	})
	if err != nil {
		return nil, PullRequestTip{}, err
	}
	var newest *nostr.Event
	var tip PullRequestTip
	for _, event := range events {
		if newest != nil && (event.CreatedAt < newest.CreatedAt ||
			(event.CreatedAt == newest.CreatedAt && bytes.Compare(event.ID[:], newest.ID[:]) >= 0)) {
			continue
		}
		if candidate, ok := pr.eligibleRevision(event); ok {
			newest, tip = &event, candidate
		}
	}
	return newest, tip, nil
}

func (pr *PR) eligibleRevision(event nostr.Event) (PullRequestTip, bool) {
	if !tagMatches(event.Tags, "E", pr.Root.ID.Hex()) || !tagMatches(event.Tags, "P", pr.Root.PubKey.Hex()) ||
		!tagMatches(event.Tags, "a", pr.Address.AsTagReference()) {
		return PullRequestTip{}, false
	}
	if !pr.mayRevise(event.PubKey) {
		return PullRequestTip{}, false
	}
	tip, err := parseTip(event)
	return tip, err == nil
}

func (pr *PR) mayRevise(signer nostr.PubKey) bool {
	return signer == pr.Root.PubKey || signer == pr.Address.PublicKey ||
		hasGrant(pr.Repository.Event.Tags, signer, "update-pr", "*")
}

func (pr *PR) latestStatus(events []nostr.Event) nostr.Kind {
	var latest *nostr.Event
	id := pr.Root.ID.Hex()
	for _, event := range events {
		linked := slices.ContainsFunc(event.Tags, func(tag nostr.Tag) bool {
			return len(tag) >= 4 && tag[0] == "e" && tag[1] == id && tag[3] == "root"
		})
		if !linked || !pr.maySetStatus(event.PubKey) {
			continue
		}
		if latest == nil || event.CreatedAt > latest.CreatedAt ||
			(event.CreatedAt == latest.CreatedAt && bytes.Compare(event.ID[:], latest.ID[:]) < 0) {
			latest = &event
		}
	}
	if latest == nil {
		return nostr.KindStatusOpen
	}
	return latest.Kind
}

func (pr *PR) maySetStatus(signer nostr.PubKey) bool {
	if signer == pr.Root.PubKey || signer == pr.Address.PublicKey {
		return true
	}
	if pr.Repository.Event.Tags.Has("permissions") {
		return hasGrant(pr.Repository.Event.Tags, signer, "set-status", "lifecycle")
	}
	return slices.Contains(pr.Repository.Maintainers, signer)
}
