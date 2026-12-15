// SPDX-License-Identifier: ISC

// Package settings reads Git Nostr settings from Git configuration.
package settings

import (
	"context"
	"errors"
	"fmt"

	"chorse.dev/walter"

	"git-nostr.dev/internal/relay"
)

// Relays reads repeatable nostr.relay entries from Git configuration.
func Relays(ctx context.Context, repo *walter.Repository) ([]string, error) {
	relays, err := repo.ConfigGetAll(ctx, "nostr.relay")
	if err != nil {
		return nil, fmt.Errorf("read Git setting nostr.relay: %w", err)
	}
	for _, url := range relays {
		if !relay.ValidURL(url) {
			return nil, errors.New("nostr.relay must contain a ws:// or wss:// relay URL of at most 255 bytes")
		}
	}
	return relays, nil
}
