// SPDX-License-Identifier: ISC

// Package repository resolves verified Nostr events into Git repository state.
package repository

import (
	"errors"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// Repository represents the announcement, Git refs, and pull requests of
// one NIP-34 repository. Construct it with New.
type Repository struct {
	owner        nostr.PubKey
	id           string
	announcement *nostr.Event
	refState     *refState
	requests     map[nostr.ID]*pullRequestEvents
}

// New creates a Repository for the given owner and nonempty identifier.
func New(owner nostr.PubKey, id string) *Repository {
	if id == "" {
		panic("repository identifier is required")
	}
	return &Repository{
		owner:    owner,
		id:       id,
		requests: make(map[nostr.ID]*pullRequestEvents),
	}
}

// Apply accepts an event whose ID and signature the caller has verified.
// Events can arrive out of order, including updates and statuses that precede
// the original pull request. Apply ignores unrelated events and returns an
// error for malformed repository links.
//
// If Apply returns false without an error, the caller may
// discard the event without losing information relevant
// to the repository.
func (r *Repository) Apply(event nostr.Event) (bool, error) {
	switch event.Kind {
	case nostr.KindRepositoryAnnouncement, nostr.KindRepositoryState:
		if event.PubKey != r.owner {
			return true, nil
		}
		identifier := singleTag(event.Tags, "d")
		if len(identifier) < 2 || identifier[1] == "" {
			return false, errors.New("event must have exactly one nonempty repository identifier")
		}
		if identifier[1] != r.id {
			return true, nil
		}
		if event.Kind == nostr.KindRepositoryState {
			return true, r.applyRefState(event)
		}
		if r.announcement == nil || nostr.IsOlder(*r.announcement, event) {
			event.Tags = event.Tags.CloneDeep()
			r.announcement = &event
		}
	case nostr.KindGitPullRequest, nostr.KindGitPullRequestUpdate:
		address, err := PullRequestTarget(event)
		if err != nil {
			return false, err
		}
		if address.PublicKey != r.owner || address.Identifier != r.id {
			return true, nil
		}
		if event.Kind == nostr.KindGitPullRequest {
			event.Tags = event.Tags.CloneDeep()
			r.request(event.ID).root = &event
			return true, nil
		}
		root, err := PullRequestUpdateRoot(event)
		if err != nil {
			return false, err
		}
		event.Tags = event.Tags.CloneDeep()
		r.request(root.ID).updates[event.ID] = event
	case nostr.KindStatusOpen, nostr.KindStatusApplied, nostr.KindStatusClosed, nostr.KindStatusDraft:
		event.Tags = event.Tags.CloneDeep()
		for _, tag := range event.Tags {
			if len(tag) < 4 || tag[0] != "e" || tag[3] != "root" {
				continue
			}
			if id, err := nostr.IDFromHex(tag[1]); err == nil && id.Hex() == tag[1] {
				r.request(id).statuses[event.ID] = event
			}
		}
	}
	return true, nil
}

// Announcement returns a detached copy of the effective announcement, if known.
func (r *Repository) Announcement() (nip34.Repository, bool) {
	if r.announcement == nil {
		return nip34.Repository{}, false
	}
	event := *r.announcement
	event.Tags = event.Tags.CloneDeep()
	return nip34.ParseRepository(event), true
}

func singleTag(tags nostr.Tags, name string) nostr.Tag {
	var found nostr.Tag
	for _, tag := range tags {
		if len(tag) > 0 && tag[0] == name {
			if found != nil {
				return nil
			}
			found = tag
		}
	}
	return found
}

func tagMatches(tags nostr.Tags, name, value string) bool {
	tag := singleTag(tags, name)
	return len(tag) >= 2 && tag[1] == value
}
