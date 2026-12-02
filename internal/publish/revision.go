// SPDX-License-Identifier: ISC

package publish

import (
	"context"
	"fmt"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/repository"
)

// Revision signs and publishes a PR revision newer than the previously verified revision.
func Revision(ctx context.Context, signer nostr.Signer, pr repository.PullRequest, address nostr.EntityPointer, repo nip34.Repository, commit, source string, client relay.Client) error {
	event := nostr.Event{
		Kind:      nostr.KindGitPullRequestUpdate,
		CreatedAt: nostr.Now(),
		Tags: nostr.Tags{
			{"E", pr.EventID.Hex()},
			{"P", pr.Author.Hex()},
			{"a", address.AsTagReference()},
			{"p", address.PublicKey.Hex()},
			{"c", commit},
			{"clone", source},
		},
	}
	if repo.EarliestUniqueCommitID != "" {
		event.Tags = append(event.Tags, nostr.Tag{"r", repo.EarliestUniqueCommitID})
	}
	previous := pr.Revision
	if previous.EventID != pr.EventID && previous.CreatedAt >= event.CreatedAt {
		event.CreatedAt = previous.CreatedAt + 1
	}
	publisher := client.WithRelays(repo.Relays)
	signed, _, err := publisher.Publish(ctx, signer, event)
	if err != nil {
		return fmt.Errorf("publish revision %s: %w", signed.ID.Hex(), err)
	}
	return nil
}
