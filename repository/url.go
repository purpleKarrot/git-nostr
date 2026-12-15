// SPDX-License-Identifier: ISC

package repository

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"
	"time"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip05"
	"fiatjaf.com/nostr/nip19"
)

// URLPrefix is the prefix of a Nostr Git URL.
const URLPrefix = "nostr://"

// IsNostrURL reports whether a URL explicitly selects the Nostr remote helper.
func IsNostrURL(endpoint string) bool {
	return strings.HasPrefix(endpoint, URLPrefix) || strings.HasPrefix(endpoint, "nostr::")
}

// ResolveURL converts a nostr:// repository URL to its NIP-34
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
func ResolveURL(ctx context.Context, raw string) (nostr.EntityPointer, error) {
	value, ok := strings.CutPrefix(raw, URLPrefix)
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

func resolveRepositoryOwner(ctx context.Context, owner string) (nostr.ProfilePointer, error) {
	prefix, decoded, err := decodeNIP19(owner)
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

func parseRepositoryNaddr(input string) (nostr.EntityPointer, error) {
	prefix, value, err := decodeNIP19(input)
	if err != nil || prefix != "naddr" {
		return nostr.EntityPointer{}, errors.New("invalid repository naddr")
	}
	ptr := value.(nostr.EntityPointer)
	if ptr.Kind != nostr.KindRepositoryAnnouncement {
		return nostr.EntityPointer{}, errors.New("address does not identify a repository announcement")
	}
	return ptr, nil
}

// TODO: Upstream a bounds check in nip19.Decode so an naddr kind TLV must
// contain exactly four bytes before decoding it. Remove this guard after
// updating to a release with that fix.
func decodeNIP19(input string) (prefix string, value any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if _, ok := recovered.(runtime.Error); !ok {
				panic(recovered)
			}
			prefix, value, err = "", nil, errors.New("invalid NIP-19 encoding")
		}
	}()
	return nip19.Decode(input)
}
