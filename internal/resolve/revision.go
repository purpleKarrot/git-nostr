// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"encoding/hex"
	"errors"

	"fiatjaf.com/nostr"
	"git-nostr.dev/internal/relay"
)

// PullRequestTip is an exact commit and the Git sources offered for it.
type PullRequestTip struct {
	// Commit is the Git object ID of the proposed tip.
	Commit string

	// Clone lists the Git endpoints offered for that commit.
	Clone []string
}

// RevisionSource describes an original PR and its latest eligible Git tip.
type RevisionSource struct {
	// ID is the ID of the original PR event.
	ID nostr.ID

	// BranchName is the proposed checkout name, or empty if the PR omits it.
	BranchName string

	// Commit is the Git object ID of the selected tip.
	Commit string

	// Clone lists the Git endpoints offered for that commit.
	Clone []string
}

// Revision resolves an original PR nevent for checkout. It returns the
// original event ID and optional branch name together with the commit and
// clone URLs from the latest eligible revision, or from the original PR
// when there are no eligible revisions.
//
// Lookups use each reference's usable relay hints, with the client's relays
// as fallback. An nevent that identifies a revision is rejected.
func Revision(ctx context.Context, nevent string, client relay.Client) (RevisionSource, error) {
	event, err := eventFromNevent(ctx, nevent, client)
	if err != nil {
		return RevisionSource{}, err
	}
	if event.Kind != nostr.KindGitPullRequest {
		return RevisionSource{}, errors.New("checkout requires the original pull request nevent")
	}
	tip, err := pullRequestTip(ctx, event, client)
	if err != nil {
		return RevisionSource{}, err
	}
	result := RevisionSource{ID: event.ID, Commit: tip.Commit, Clone: tip.Clone}
	if tag := event.Tags.Find("branch-name"); len(tag) >= 2 {
		result.BranchName = tag[1]
	}
	return result, nil
}

func pullRequestTip(ctx context.Context, linked nostr.Event, client relay.Client) (PullRequestTip, error) {
	root := linked
	if linked.Kind == nostr.KindGitPullRequestUpdate {
		ref, err := originalPullRequest(linked)
		if err != nil {
			return PullRequestTip{}, err
		}
		reader := client.WithRelays(ref.Relays)
		root, err = reader.FetchEvent(ctx, ref.ID)
		if err != nil {
			return PullRequestTip{}, err
		}
	}
	address, err := pullRequestAddress(root)
	if err != nil {
		return PullRequestTip{}, err
	}

	// The author and owner can update the PR without consulting delegated grants.
	exact := linked.Kind == nostr.KindGitPullRequestUpdate
	target := &PR{Root: root, Address: address}
	if !exact || (linked.PubKey != root.PubKey && linked.PubKey != address.PublicKey) {
		target.Repository, err = AnnouncementAtAddress(ctx, address, client)
		if err != nil && !errors.Is(err, ErrAnnouncementNotFound) {
			return PullRequestTip{}, err
		}
	}
	if exact {
		tip, ok := target.eligibleRevision(linked)
		if !ok {
			return PullRequestTip{}, errors.New("invalid or unauthorized PR revision")
		}
		return tip, nil
	}

	newest, tip, err := target.latestRevision(ctx, client.WithRelays(address.Relays))
	if err != nil {
		return PullRequestTip{}, err
	}
	if newest == nil {
		return parseTip(root)
	}
	return tip, nil
}

func originalPullRequest(revision nostr.Event) (nostr.EventPointer, error) {
	ref := singleTag(revision.Tags, "E")
	if len(ref) < 2 {
		return nostr.EventPointer{}, errors.New("PR revision must reference one original PR")
	}
	id, err := nostr.IDFromHex(ref[1])
	if err != nil {
		return nostr.EventPointer{}, errors.New("invalid original PR event ID")
	}
	return nostr.EventPointer{ID: id, Relays: ref[2:min(len(ref), 3)]}, nil
}

func pullRequestAddress(root nostr.Event) (nostr.EntityPointer, error) {
	if root.Kind != nostr.KindGitPullRequest {
		return nostr.EntityPointer{}, errors.New("expected an original pull request event")
	}
	tag := singleTag(root.Tags, "a")
	if len(tag) < 2 {
		return nostr.EntityPointer{}, errors.New("PR must identify one target repository")
	}
	address, ok := canonicalRepositoryAddress(tag[1])
	if !ok {
		return nostr.EntityPointer{}, errors.New("invalid PR target repository address")
	}
	address.Relays = tag[2:min(len(tag), 3)]

	return address, nil
}

func hasGrant(tags nostr.Tags, signer nostr.PubKey, operation, scope string) bool {
	if !tagMatches(tags, "permissions", "1") {
		return false
	}
	for _, tag := range tags {
		if len(tag) == 4 && tag[0] == "permission" && tag[1] == signer.Hex() &&
			((tag[2] == operation && tag[3] == scope) || (tag[2] == "*" && tag[3] == "*")) {
			return true
		}
	}
	return false
}

func parseTip(event nostr.Event) (PullRequestTip, error) {
	commit, clone := singleTag(event.Tags, "c"), singleTag(event.Tags, "clone")
	if len(commit) != 2 || (len(commit[1]) != 40 && len(commit[1]) != 64) || len(clone) < 2 {
		return PullRequestTip{}, errors.New("PR tip must have a commit ID and clone URLs")
	}
	if _, err := hex.DecodeString(commit[1]); err != nil {
		return PullRequestTip{}, errors.New("invalid PR commit ID")
	}
	return PullRequestTip{Commit: commit[1], Clone: clone[1:]}, nil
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
