// SPDX-License-Identifier: ISC

// Package resolve handles Nostr repository references, event pointers, and Git URLs.
package resolve

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip05"
	"fiatjaf.com/nostr/nip19"
)

const repositoryURLPrefix = "nostr://"

// RepositoryAddress converts a nostr:// repository URL to its NIP-34
// announcement address and relay hints. It accepts:
//
//   - nostr://<naddr>
//   - nostr://<owner>/<identifier>
//   - nostr://<owner>/<relay-hint>/<identifier>
//
// The owner is an npub or a NIP-05 name. Resolving a NIP-05 name may make a
// network request and supply relay hints. Percent-encode the identifier and
// explicit relay hint as path segments. A relay hint without a scheme uses
// wss://.
//
// This function resolves repository identity. Individual event URLs use the
// remote helper's nevent lookup.
func RepositoryAddress(ctx context.Context, raw string) (nostr.EntityPointer, error) {
	value, ok := strings.CutPrefix(raw, repositoryURLPrefix)
	if !ok {
		return nostr.EntityPointer{}, errors.New("expected a nostr:// repository URL")
	}
	parts := strings.Split(value, "/")
	if len(parts) == 1 {
		return parseRepositoryNaddr(value)
	}
	if len(parts) > 3 || strings.ContainsAny(value, "?#") {
		return nostr.EntityPointer{}, errors.New("invalid Nostr repository URL")
	}
	id, err := url.PathUnescape(parts[len(parts)-1])
	if err != nil || id == "" {
		return nostr.EntityPointer{}, errors.New("invalid Nostr repository identifier")
	}

	owner, err := resolveRepositoryOwner(ctx, parts[0])
	if err != nil {
		return nostr.EntityPointer{}, err
	}
	address := nostr.EntityPointer{
		Kind:       nostr.KindRepositoryAnnouncement,
		PublicKey:  owner.PublicKey,
		Identifier: id,
		Relays:     owner.Relays,
	}
	if len(parts) == 2 {
		return address, nil
	}

	hint, err := url.PathUnescape(parts[1])
	if err != nil || hint == "" {
		return nostr.EntityPointer{}, errors.New("invalid Nostr relay hint")
	}
	if !strings.Contains(hint, "://") {
		hint = "wss://" + hint
	}
	if !relay.ValidURL(hint) {
		return nostr.EntityPointer{}, errors.New("invalid Nostr relay hint")
	}
	address.Relays = append(address.Relays, hint)
	return address, nil
}

// RepositoryURL formats a nostr:// remote URL from the owner's npub and the
// escaped repository identifier. Resolving the URL uses the client's configured relays.
func RepositoryURL(address nostr.EntityPointer) string {
	return repositoryURLPrefix + nip19.EncodeNpub(address.PublicKey) + "/" + url.PathEscape(address.Identifier)
}

func resolveRepositoryOwner(ctx context.Context, owner string) (nostr.ProfilePointer, error) {
	prefix, decoded, err := nip19.Decode(owner)
	if err == nil && prefix == "npub" {
		return nostr.ProfilePointer{PublicKey: decoded.(nostr.PubKey)}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	profile, err := nip05.QueryIdentifier(ctx, owner)
	if err != nil {
		return nostr.ProfilePointer{}, fmt.Errorf("resolve NIP-05 repository owner %q: %w", owner, err)
	}

	return *profile, nil
}

func parseRepositoryAddress(input string) (nostr.EntityPointer, error) {
	address, err := nostr.ParseAddrString(input)
	if err != nil || !strings.HasPrefix(input, "30617:") {
		return nostr.EntityPointer{}, errors.New("invalid canonical repository address")
	}
	return address, nil
}

func parseRepositoryNaddr(input string) (nostr.EntityPointer, error) {
	prefix, value, err := nip19.Decode(input)
	if err != nil || prefix != "naddr" {
		return nostr.EntityPointer{}, errors.New("invalid repository naddr")
	}
	ptr := value.(nostr.EntityPointer)
	if ptr.Kind != nostr.KindRepositoryAnnouncement {
		return nostr.EntityPointer{}, errors.New("address does not identify a repository announcement")
	}
	return ptr, nil
}

func canonicalRepositoryAddress(value string) (nostr.EntityPointer, bool) {
	address, err := nostr.ParseAddrString(value)
	return address, err == nil && address.Kind == nostr.KindRepositoryAnnouncement &&
		address.Identifier != "" && value == address.AsTagReference()
}
