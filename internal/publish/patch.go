// SPDX-License-Identifier: ISC

package publish

import (
	"context"
	"fmt"
	"slices"
	"unicode/utf8"

	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/nip34"
)

// PatchSeries publishes the series in order and returns its final event pointer.
func PatchSeries(ctx context.Context, signer nostr.Signer, target nip34.Repository, client relay.Client, patches []string) (string, error) {
	if len(patches) == 0 {
		panic("empty patch series")
	}
	for i, patch := range patches {
		if !utf8.ValidString(patch) {
			return "", fmt.Errorf("patch %d contains invalid UTF-8", i+1)
		}
	}
	publisher := client.WithRelays(target.Relays)
	var last nostr.Event
	var lastRelays []string
	for i, patch := range patches {
		event := patchEvent(target, patch, last.ID)
		signed, accepted, err := publisher.Publish(ctx, signer, event)
		if err != nil {
			return "", fmt.Errorf("published %d of %d patches; patch %d: %w", i, len(patches), i+1, err)
		}
		for _, url := range publisher.URLs() {
			if !slices.Contains(accepted, url) {
				publisher.RemoveRelay(url)
			}
		}
		last, lastRelays = signed, accepted
	}

	slices.Sort(lastRelays)
	return nip19.EncodeNeventWithKind(last.ID, lastRelays, last.PubKey, last.Kind), nil
}

func patchEvent(target nip34.Repository, content string, previous nostr.ID) nostr.Event {
	address := nostr.EntityPointer{
		Kind:       nostr.KindRepositoryAnnouncement,
		PublicKey:  target.Event.PubKey,
		Identifier: target.ID,
	}
	tags := nostr.Tags{
		{"a", address.AsTagReference()},
		{"p", address.PublicKey.Hex()},
	}
	if target.EarliestUniqueCommitID != "" {
		tags = append(tags, nostr.Tag{"r", target.EarliestUniqueCommitID})
	}
	if previous == nostr.ZeroID {
		tags = append(tags, nostr.Tag{"t", "root"})
	} else {
		tags = append(tags, nostr.Tag{"e", previous.Hex(), "", "reply"})
	}
	return nostr.Event{
		Kind:      nostr.KindPatch,
		CreatedAt: nostr.Now(),
		Content:   content,
		Tags:      tags,
	}
}
