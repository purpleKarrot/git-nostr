// SPDX-License-Identifier: ISC

package repository

import (
	"errors"
	"slices"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// PullRequest contains the author's identity, proposed revision, and lifecycle status.
type PullRequest struct {
	Author     nostr.PubKey
	EventID    nostr.ID
	BranchName string
	Revision   Revision
	Status     Status
	CreatedAt  nostr.Timestamp
}

// Revision identifies a proposed Git commit and the event that advertised it.
type Revision struct {
	Author    nostr.PubKey
	EventID   nostr.ID
	Commit    string
	CloneURLs []string
	CreatedAt nostr.Timestamp
}

// Status is a pull request's lifecycle state.
type Status struct {
	Kind      nostr.Kind
	EventID   nostr.ID
	CreatedAt nostr.Timestamp
}

// PullRequestTarget returns the target repository address and optional relay hint
// from a PR or PR update. It parses the link without verifying the event.
func PullRequestTarget(event nostr.Event) (nostr.EntityPointer, error) {
	if event.Kind != nostr.KindGitPullRequest && event.Kind != nostr.KindGitPullRequestUpdate {
		return nostr.EntityPointer{}, errors.New("expected a PR or PR update event")
	}
	tag := singleTag(event.Tags, "a")
	if len(tag) < 2 {
		return nostr.EntityPointer{}, errors.New("PR event must identify exactly one target repository")
	}
	address, err := nostr.ParseAddrString(tag[1])
	if err != nil || address.Kind != nostr.KindRepositoryAnnouncement ||
		address.Identifier == "" || address.AsTagReference() != tag[1] {
		return nostr.EntityPointer{}, errors.New("invalid PR target repository address")
	}
	if len(tag) >= 3 && tag[2] != "" {
		address.Relays = []string{tag[2]}
	}
	return address, nil
}

// PullRequestUpdateRoot returns the original PR ID and optional relay hint
// from a PR update. It parses the link without verifying the event.
func PullRequestUpdateRoot(event nostr.Event) (nostr.EventPointer, error) {
	if event.Kind != nostr.KindGitPullRequestUpdate {
		return nostr.EventPointer{}, errors.New("expected a PR update event")
	}
	tag := singleTag(event.Tags, "E")
	if len(tag) < 2 {
		return nostr.EventPointer{}, errors.New("PR update must identify one original PR")
	}
	id, err := nostr.IDFromHex(tag[1])
	if err != nil || id.Hex() != tag[1] {
		return nostr.EventPointer{}, errors.New("invalid original PR event ID")
	}
	pointer := nostr.EventPointer{ID: id}
	if len(tag) >= 3 && tag[2] != "" {
		pointer.Relays = []string{tag[2]}
	}
	return pointer, nil
}

type pullRequestEvents struct {
	root     *nostr.Event
	updates  map[nostr.ID]nostr.Event
	statuses map[nostr.ID]nostr.Event
}

func (r *Repository) request(id nostr.ID) *pullRequestEvents {
	request := r.requests[id]
	if request == nil {
		request = &pullRequestEvents{
			updates:  make(map[nostr.ID]nostr.Event),
			statuses: make(map[nostr.ID]nostr.Event),
		}
		r.requests[id] = request
	}
	return request
}

// PullRequests returns the known pull requests keyed by their original event IDs.
// A pull request without a usable tip has a zero Revision. Modifying the
// returned data does not affect the repository.
func (r *Repository) PullRequests() map[nostr.ID]PullRequest {
	announcement, _ := r.Announcement()
	requests := make(map[nostr.ID]PullRequest)
	for id, events := range r.requests {
		if events.root == nil {
			continue
		}
		var branchName string
		if tag := events.root.Tags.Find("branch-name"); len(tag) >= 2 {
			branchName = tag[1]
		}
		requests[id] = PullRequest{
			EventID:    id,
			Author:     events.root.PubKey,
			BranchName: branchName,
			Revision:   r.revision(events),
			Status:     r.status(events, announcement),
			CreatedAt:  events.root.CreatedAt,
		}
	}
	return requests
}

// CanUpdatePR reports whether signer may update the pull request identified by
// its original event ID, based on the events applied so far.
func (r *Repository) CanUpdatePR(id nostr.ID, signer nostr.PubKey) bool {
	request := r.requests[id]
	if request == nil || request.root == nil || !r.canRevise(signer, request.root.PubKey) {
		return false
	}
	announcement, _ := r.Announcement()
	kind := r.status(request, announcement).Kind
	return kind != nostr.KindStatusClosed && kind != nostr.KindStatusApplied
}

func (r *Repository) canRevise(signer, author nostr.PubKey) bool {
	return signer == author || signer == r.owner
}

func (r *Repository) revision(request *pullRequestEvents) Revision {
	root := *request.root
	author := root.PubKey.Hex()
	var newest *nostr.Event
	var selected Revision
	for _, event := range request.updates {
		if !tagMatches(event.Tags, "P", author) ||
			!r.canRevise(event.PubKey, root.PubKey) ||
			(newest != nil && !nostr.IsOlder(*newest, event)) {
			continue
		}
		if candidate, ok := parseTip(event); ok {
			newest, selected = &event, candidate
		}
	}
	if newest == nil {
		selected, _ = parseTip(root)
	}
	return selected
}

func (r *Repository) status(request *pullRequestEvents, announcement nip34.Repository) Status {
	var latest *nostr.Event
	for _, event := range request.statuses {
		if !r.canSetStatus(event.PubKey, request.root.PubKey, announcement) {
			continue
		}
		if latest == nil || nostr.IsOlder(*latest, event) {
			latest = &event
		}
	}
	if latest == nil {
		return Status{Kind: nostr.KindStatusOpen, CreatedAt: request.root.CreatedAt}
	}
	return Status{Kind: latest.Kind, EventID: latest.ID, CreatedAt: latest.CreatedAt}
}

func (r *Repository) canSetStatus(signer, author nostr.PubKey, announcement nip34.Repository) bool {
	return signer == author || signer == r.owner || slices.Contains(announcement.Maintainers, signer)
}

func parseTip(event nostr.Event) (Revision, bool) {
	commit, clone := singleTag(event.Tags, "c"), singleTag(event.Tags, "clone")
	if len(commit) != 2 || !validCommit(commit[1]) || len(clone) < 2 {
		return Revision{}, false
	}
	return Revision{
		Commit:    commit[1],
		EventID:   event.ID,
		Author:    event.PubKey,
		CreatedAt: event.CreatedAt,
		CloneURLs: slices.Clone(clone[1:]),
	}, true
}
