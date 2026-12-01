// SPDX-License-Identifier: ISC

// Package repository resolves verified Nostr events into Git repository state.
package repository

import (
	"bytes"
	"errors"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// Repository holds the events needed to resolve one repository's announcement,
// Git refs, and pull requests. Its zero value is not usable. Use New to construct it.
type Repository struct {
	owner        nostr.PubKey
	id           string
	announcement *nostr.Event
	refState     *refState
	requests     map[nostr.ID]*pullRequestEvents
}

// New creates an empty NIP-34 repository for the owner and identifier.
func New(owner nostr.PubKey, id string) (*Repository, error) {
	if id == "" {
		return nil, errors.New("repository identifier is required")
	}
	return &Repository{
		owner:    owner,
		id:       id,
		requests: make(map[nostr.ID]*pullRequestEvents),
	}, nil
}

// Apply accepts an event whose ID and signature the caller has verified.
// It ignores unrelated events and retains updates and statuses received before
// their original PR. Malformed repository links return an error.
func (r *Repository) Apply(event nostr.Event) error {
	switch event.Kind {
	case nostr.KindRepositoryAnnouncement, nostr.KindRepositoryState:
		if event.PubKey != r.owner {
			return nil
		}
		identifier := singleTag(event.Tags, "d")
		if len(identifier) < 2 || identifier[1] == "" {
			return errors.New("event must have exactly one nonempty repository identifier")
		}
		if identifier[1] != r.id {
			return nil
		}
		if event.Kind == nostr.KindRepositoryState {
			return r.applyRefState(event)
		}
		if r.announcement == nil || newer(event, *r.announcement) {
			event.Tags = event.Tags.CloneDeep()
			r.announcement = &event
		}
	case nostr.KindGitPullRequest:
		matches, err := r.matchesPRTarget(event.Tags)
		if err != nil || !matches {
			return err
		}
		request := r.request(event.ID)
		event.Tags = event.Tags.CloneDeep()
		request.root = &event
	case nostr.KindGitPullRequestUpdate:
		matches, err := r.matchesPRTarget(event.Tags)
		if err != nil || !matches {
			return err
		}
		root := singleTag(event.Tags, "E")
		if len(root) < 2 {
			return errors.New("PR update must identify one original PR")
		}
		id, err := nostr.IDFromHex(root[1])
		if err != nil {
			return err
		}
		request := r.request(id)
		event.Tags = event.Tags.CloneDeep()
		request.updates[event.ID] = event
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
	return nil
}

// matchesPRTarget distinguishes malformed repository links from valid links
// to a different repository.
func (r *Repository) matchesPRTarget(tags nostr.Tags) (bool, error) {
	target := singleTag(tags, "a")
	if len(target) < 2 {
		return false, errors.New("PR event must identify exactly one target repository")
	}
	address, err := nostr.ParseAddrString(target[1])
	if err != nil || address.Kind != nostr.KindRepositoryAnnouncement ||
		address.Identifier == "" || address.AsTagReference() != target[1] {
		return false, errors.New("invalid PR target repository address")
	}
	return address.PublicKey == r.owner && address.Identifier == r.id, nil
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

func newer(candidate, current nostr.Event) bool {
	return candidate.CreatedAt > current.CreatedAt ||
		(candidate.CreatedAt == current.CreatedAt && bytes.Compare(candidate.ID[:], current.ID[:]) < 0)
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
