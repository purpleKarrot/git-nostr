// SPDX-License-Identifier: ISC

// Package resolve handles Nostr repository references, event pointers, and Git URLs.
package resolve

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/repository"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

// RepositoryURL formats a nostr:// remote URL from the owner's npub and the
// escaped repository identifier. Resolving the URL uses the client's configured relays.
func RepositoryURL(address nostr.EntityPointer) string {
	return repository.URLPrefix + nip19.EncodeNpub(address.PublicKey) + "/" + url.PathEscape(address.Identifier)
}

func parseRepositoryAddress(input string) (nostr.EntityPointer, error) {
	address, err := nostr.ParseAddrString(input)
	if err != nil || !strings.HasPrefix(input, "30617:") {
		return nostr.EntityPointer{}, errors.New("invalid canonical repository address")
	}
	return address, nil
}

func canonicalRepositoryAddress(value string) (nostr.EntityPointer, bool) {
	address, err := nostr.ParseAddrString(value)
	return address, err == nil && address.Kind == nostr.KindRepositoryAnnouncement &&
		address.Identifier != "" && value == address.AsTagReference()
}

func fetchAndApply(ctx context.Context, state *repository.Repository, client relay.Client, filter nostr.Filter) error {
	events, err := client.Fetch(ctx, filter)
	if err != nil {
		return err
	}
	for _, event := range events {
		_, _ = state.Apply(event)
	}
	return nil
}
