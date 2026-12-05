// SPDX-License-Identifier: ISC

package publish

import (
	"context"
	"slices"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// Announcement publishes a repository draft to the advertised and selected relays,
// preserving tags outside the edited fields.
func Announcement(ctx context.Context, client relay.Client, signer nostr.Signer, repo nip34.Repository) error {
	publisher := client.WithRelays(repo.Relays)
	event := repo.ToEvent()
	editable := []string{"name", "description", "web", "clone", "relays"}
	tags := slices.DeleteFunc(slices.Clone(repo.Tags), func(tag nostr.Tag) bool {
		return len(tag) > 0 && slices.Contains(editable, tag[0])
	})
	for _, tag := range event.Tags {
		if !tags.Has(tag[0]) {
			tags = append(tags, tag)
		}
	}
	event.Tags = tags
	event.CreatedAt = max(event.CreatedAt, repo.CreatedAt+1)
	_, _, err := publisher.Publish(ctx, signer, event)
	return err
}
