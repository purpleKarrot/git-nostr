// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"

	"fiatjaf.com/nostr"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/repository"
)

// Revision resolves an original PR nevent for checkout. It returns the
// original event ID and optional branch name together with the commit and
// clone URLs from the latest eligible revision, or from the original PR
// when there are no eligible revisions.
//
// Lookups use each reference's usable relay hints, with the client's relays
// as fallback. An nevent that identifies a revision is rejected.
func Revision(ctx context.Context, nevent string, client relay.Client) (repository.PullRequest, error) {
	event, err := eventFromNevent(ctx, nevent, client)
	if err != nil {
		return repository.PullRequest{}, err
	}
	if event.Kind != nostr.KindGitPullRequest {
		return repository.PullRequest{}, errors.New("checkout requires the original pull request nevent")
	}
	return pullRequestTip(ctx, event, client)
}

func pullRequestTip(ctx context.Context, linked nostr.Event, client relay.Client) (repository.PullRequest, error) {
	root := linked
	exact := linked.Kind == nostr.KindGitPullRequestUpdate
	if exact {
		ref, err := repository.PullRequestUpdateRoot(linked)
		if err != nil {
			return repository.PullRequest{}, err
		}
		root, err = client.WithRelays(ref.Relays).FetchEvent(ctx, ref.ID)
		if err != nil {
			return repository.PullRequest{}, err
		}
	}
	pr, err := newPullRequest(root)
	if err != nil {
		return repository.PullRequest{}, err
	}
	if exact {
		if err := pr.state.Apply(linked); err != nil {
			return repository.PullRequest{}, err
		}
	} else if err := pr.fetchRevisions(ctx, client.WithRelays(pr.Address.Relays)); err != nil {
		return repository.PullRequest{}, err
	}
	resolved := pr.state.PullRequests()[root.ID]
	if exact && resolved.Revision.EventID != linked.ID {
		return repository.PullRequest{}, errors.New("invalid or unauthorized PR revision")
	}
	if resolved.Revision.Commit == "" {
		return repository.PullRequest{}, errors.New("PR tip must have a commit ID and clone URLs")
	}
	return resolved, nil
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
