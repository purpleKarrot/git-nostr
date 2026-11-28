// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
)

// PatchSeries starts from the nevent of the final patch and follows its
// signed reply links back to the series root. It returns the mail patch
// contents in application order.
//
// The initial lookup uses the nevent's usable relay hints, falling back to
// the client's relays. The lookup follows usable relay hints in repository
// and predecessor tags as it walks the chain. Missing predecessors and
// patches with inconsistent authors or repository addresses return errors.
func PatchSeries(ctx context.Context, nevent string, client relay.Client) ([]string, error) {
	pointer, err := parseEvent(nevent)
	if err != nil {
		return nil, err
	}
	hints := pointer.Relays
	reader := client.WithRelays(hints)
	last, err := reader.FetchEvent(ctx, pointer.ID)
	if err != nil {
		return nil, err
	}
	address := singleTag(last.Tags, "a")
	if len(address) < 2 {
		return nil, errors.New("patch must identify one target repository")
	}
	if _, ok := canonicalRepositoryAddress(address[1]); !ok {
		return nil, errors.New("invalid patch target repository address")
	}
	if len(address) >= 3 && relay.ValidURL(address[2]) && !slices.Equal(hints, address[2:3]) {
		hints = address[2:3]
		reader = client.WithRelays(hints)
	}

	var patches []string
	for event := last; ; {
		if event.Kind != nostr.KindPatch || event.PubKey != last.PubKey ||
			!tagMatches(event.Tags, "a", address[1]) || event.Content == "" {
			return nil, fmt.Errorf("invalid patch or inconsistent series at %s", event.ID.Hex())
		}
		patches = append(patches, event.Content)
		previous, err := patchPredecessor(event)
		if err != nil {
			return nil, err
		}
		if previous == nil {
			slices.Reverse(patches)
			return patches, nil
		}
		if len(previous.Relays) > 0 && !slices.Equal(hints, previous.Relays) {
			hints = previous.Relays
			reader = client.WithRelays(hints)
		}
		event, err = reader.FetchEvent(ctx, previous.ID)
		if err != nil {
			return nil, fmt.Errorf("fetch patch predecessor %s: %w", previous.ID.Hex(), err)
		}
	}
}

func patchPredecessor(event nostr.Event) (*nostr.EventPointer, error) {
	var reply nostr.Tag
	for _, tag := range event.Tags {
		if len(tag) >= 4 && tag[0] == "e" && tag[3] == "reply" {
			if reply != nil {
				return nil, errors.New("patch has multiple predecessor links")
			}
			reply = tag
		}
	}
	if event.Tags.ContainsAny("t", []string{"root", "root-revision"}) {
		if event.Tags.ContainsAny("t", []string{"root"}) && reply != nil {
			return nil, errors.New("root patch must not have a predecessor")
		}
		return nil, nil
	}
	if reply == nil {
		return nil, fmt.Errorf("patch %s has no reply link to its predecessor", event.ID.Hex())
	}
	id, err := nostr.IDFromHex(reply[1])
	if err != nil {
		return nil, fmt.Errorf("invalid predecessor ID for patch %s: %w", event.ID.Hex(), err)
	}
	pointer := &nostr.EventPointer{ID: id}
	if relay.ValidURL(reply[2]) {
		pointer.Relays = reply[2:3]
	}
	return pointer, nil
}
