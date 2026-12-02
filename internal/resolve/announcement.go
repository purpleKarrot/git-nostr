// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/repository"
)

// ErrAnnouncementNotFound means no valid announcement was returned by the relays.
var ErrAnnouncementNotFound = errors.New("repository announcement not found")

// Announcement fetches the newest verified repository announcement for a
// destination. It accepts:
//
//   - A nostr:// repository URL, using the forms in [repository.ResolveURL].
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
	state, err := repository.New(address.PublicKey, address.Identifier)
	if err != nil {
		return nip34.Repository{}, err
	}
	if err := fetchAndApply(ctx, state, client.WithRelays(address.RelayHints()), address.AsFilter()); err != nil {
		return nip34.Repository{}, err
	}
	if announcement, ok := state.Announcement(); ok {
		return announcement, nil
	}
	return nip34.Repository{}, ErrAnnouncementNotFound
}

func parseAnnouncement(event nostr.Event) (nip34.Repository, error) {
	state, err := repository.New(event.PubKey, event.Tags.GetD())
	if err != nil {
		return nip34.Repository{}, err
	}
	if err := state.Apply(event); err != nil {
		return nip34.Repository{}, err
	}
	announcement, _ := state.Announcement()
	return announcement, nil
}

func repositoryDestination(ctx context.Context, target string) (nostr.EntityPointer, error) {
	switch {
	case strings.HasPrefix(target, repository.URLPrefix):
		return repository.ResolveURL(ctx, target)
	case strings.HasPrefix(target, "30617:"):
		return parseRepositoryAddress(target)
	case strings.HasPrefix(strings.ToLower(target), "naddr1"):
		return repository.ResolveURL(ctx, repository.URLPrefix+target)
	case target == "":
		return nostr.EntityPointer{}, errors.New("repository target is required")
	default:
		return nostr.EntityPointer{}, errors.New("repository target must be a Nostr address or URL")
	}
}
