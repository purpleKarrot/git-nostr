// SPDX-License-Identifier: ISC

package resolve

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"git-nostr.dev/internal/relay"
)

// ErrAnnouncementNotFound means no valid announcement was returned by the relays.
var ErrAnnouncementNotFound = errors.New("repository announcement not found")

// Announcement fetches the newest verified repository announcement for a
// destination. It accepts:
//
//   - A nostr:// repository URL, using the forms in [RepositoryAddress].
//   - A bare NIP-19 naddr or canonical 30617:<owner-pubkey>:<identifier> address.
//
// It uses the resolved address's relay hints when usable and the client's
// relays otherwise. It returns [ErrAnnouncementNotFound] when the lookup
// completes without a valid announcement.
func Announcement(ctx context.Context, destination string, client relay.Client) (nip34.Repository, error) {
	address, err := repositoryDestination(ctx, destination)
	if err != nil {
		return nip34.Repository{}, err
	}
	return AnnouncementAtAddress(ctx, address, client)
}

// AnnouncementAtAddress fetches the newest signed announcement matching the
// owner and identifier in a kind-30617 address. It uses usable address hints
// first and falls back to the client's relays when there are none.
//
// For events with the same timestamp, the lowest event ID wins. A completed
// lookup without a valid match returns [ErrAnnouncementNotFound]. Fetch
// errors are returned even if the relays supplied partial results.
func AnnouncementAtAddress(ctx context.Context, address nostr.EntityPointer, client relay.Client) (nip34.Repository, error) {
	if address.Kind != nostr.KindRepositoryAnnouncement {
		return nip34.Repository{}, errors.New("expected a repository announcement address")
	}
	reader := client.WithRelays(address.RelayHints())
	events, err := reader.Fetch(ctx, address.AsFilter())
	if err != nil {
		return nip34.Repository{}, err
	}
	var newest nip34.Repository
	found := false
	for _, event := range events {
		repo, err := parseAnnouncement(event, address.Identifier)
		if err != nil {
			continue
		}
		if !found || repo.CreatedAt > newest.CreatedAt ||
			(repo.CreatedAt == newest.CreatedAt && bytes.Compare(repo.Event.ID[:], newest.Event.ID[:]) < 0) {
			newest, found = repo, true
		}
	}
	if !found {
		return nip34.Repository{}, ErrAnnouncementNotFound
	}
	return newest, nil
}

func parseAnnouncement(event nostr.Event, identifier string) (nip34.Repository, error) {
	if !tagMatches(event.Tags, "d", identifier) {
		return nip34.Repository{}, errors.New("event must have exactly one d tag with the expected repository identifier")
	}
	return nip34.ParseRepository(event), nil
}

func repositoryDestination(ctx context.Context, target string) (nostr.EntityPointer, error) {
	switch {
	case strings.HasPrefix(target, repositoryURLPrefix):
		return RepositoryAddress(ctx, target)
	case strings.HasPrefix(target, "30617:"):
		return parseRepositoryAddress(target)
	case strings.HasPrefix(strings.ToLower(target), "naddr1"):
		return parseRepositoryNaddr(target)
	case target == "":
		return nostr.EntityPointer{}, errors.New("repository target is required")
	default:
		return nostr.EntityPointer{}, errors.New("repository target must be a Nostr address or URL")
	}
}
