// SPDX-License-Identifier: ISC

// Package publish constructs, signs, and publishes NIP-34 events.
package publish

import (
	"context"
	"fmt"
	"slices"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/nip34"
)

// PullRequest publishes a PR and returns its pointer when at least one relay accepts it.
func PullRequest(ctx context.Context, signer nostr.Signer, target nip34.Repository, client relay.Client, branch, commit, subject, source string) (string, error) {
	publisher := client.WithRelays(target.Relays)
	event, accepted, err := publisher.Publish(ctx, signer, pullRequestEvent(target, branch, commit, subject, source))
	if len(accepted) == 0 {
		return "", fmt.Errorf("publish PR: %w", err)
	}
	slices.Sort(accepted)
	return nip19.EncodeNeventWithKind(event.ID, accepted, event.PubKey, event.Kind), err
}

func pullRequestEvent(target nip34.Repository, branch, commit, subject, source string) nostr.Event {
	address := nostr.EntityPointer{
		Kind:       nostr.KindRepositoryAnnouncement,
		PublicKey:  target.Event.PubKey,
		Identifier: target.ID,
	}
	tags := nostr.Tags{
		{"a", address.AsTagReference()},
		{"p", address.PublicKey.Hex()},
		{"subject", subject},
		{"c", commit},
		{"clone", source},
		{"branch-name", branch},
	}
	if target.EarliestUniqueCommitID != "" {
		tags = append(tags, nostr.Tag{"r", target.EarliestUniqueCommitID})
	}
	return nostr.Event{
		Kind:      nostr.KindGitPullRequest,
		CreatedAt: nostr.Now(),
		Tags:      tags,
	}
}
