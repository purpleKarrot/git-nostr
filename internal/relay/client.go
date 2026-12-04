// SPDX-License-Identifier: ISC

// Package relay sends and receives Nostr events through a selected set of relays.
package relay

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"time"

	"fiatjaf.com/nostr"
)

const fetchTimeout = 5 * time.Second

// Client fetches and publishes Nostr events through a selected set of relays.
type Client interface {
	// WithRelays creates an independent selection, using the current URLs if no supplied URLs are usable.
	WithRelays(relays []string) Client

	// RemoveRelay excludes a selected URL without closing its pooled connection.
	RemoveRelay(url string)

	// URLs returns a copy of the selected relay URLs.
	URLs() []string

	// Fetch returns verified events matching filter, with partial results on timeout.
	Fetch(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error)

	// FetchEvent returns the verified event with the requested ID.
	FetchEvent(ctx context.Context, id nostr.ID) (nostr.Event, error)

	// Publish signs the event and reports accepting relays and any failures.
	Publish(ctx context.Context, signer nostr.Signer, event nostr.Event) (nostr.Event, []string, error)
}

type client struct {
	pool *nostr.Pool
	urls []string
}

// NewClient uses the caller's pool and requires at least one usable relay URL.
// The pool must verify relay signatures. Leave RelayOptions.AssumeValid disabled.
func NewClient(pool *nostr.Pool, relays []string) (Client, error) {
	urls := relayURLs(relays)
	if len(urls) == 0 {
		return nil, errors.New("no relay URLs available")
	}
	return &client{pool: pool, urls: urls}, nil
}

func (c *client) WithRelays(relays []string) Client {
	urls := relayURLs(relays)
	if len(urls) == 0 {
		urls = slices.Clone(c.urls)
	}
	return &client{pool: c.pool, urls: urls}
}

func (c *client) RemoveRelay(url string) {
	c.urls = slices.DeleteFunc(c.urls, func(selected string) bool {
		return selected == url
	})
}

func (c *client) URLs() []string {
	return slices.Clone(c.urls)
}

func (c *client) Fetch(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	var events []nostr.Event
	replies := c.pool.FetchMany(ctx, c.urls, filter, nostr.SubscriptionOptions{})
	for {
		select {
		case <-ctx.Done():
			return events, ctx.Err()
		case response, ok := <-replies:
			if !ok {
				return events, ctx.Err()
			}
			if response.Event.CheckID() {
				events = append(events, response.Event)
			}
		}
	}
}

func (c *client) FetchEvent(ctx context.Context, id nostr.ID) (nostr.Event, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	replies := c.pool.FetchMany(ctx, c.urls, nostr.Filter{IDs: []nostr.ID{id}}, nostr.SubscriptionOptions{})
	for {
		select {
		case <-ctx.Done():
			return nostr.Event{}, ctx.Err()
		case response, ok := <-replies:
			if !ok {
				if err := ctx.Err(); err != nil {
					return nostr.Event{}, err
				}
				return nostr.Event{}, fmt.Errorf("verified event %s not found", id.Hex())
			}
			if response.Event.CheckID() {
				return response.Event, nil
			}
		}
	}
}

func (c *client) Publish(ctx context.Context, signer nostr.Signer, event nostr.Event) (nostr.Event, []string, error) {
	if err := signer.SignEvent(ctx, &event); err != nil {
		return nostr.Event{}, nil, err
	}
	var failures []error
	var accepted []string
	results := c.pool.PublishMany(ctx, c.urls, event)
	for {
		select {
		case <-ctx.Done():
			return event, accepted, errors.Join(append(failures, ctx.Err())...)
		case result, ok := <-results:
			if !ok {
				return event, accepted, errors.Join(failures...)
			}
			if result.Error != nil {
				failures = append(failures, fmt.Errorf("publish to %s: %w", result.RelayURL, result.Error))
			} else {
				accepted = append(accepted, result.RelayURL)
			}
		}
	}
}

func relayURLs(relays []string) []string {
	var urls []string
	for _, relay := range relays {
		if ValidURL(relay) {
			normalized := nostr.NormalizeURL(relay)
			if ValidURL(normalized) && !slices.Contains(urls, normalized) {
				urls = append(urls, normalized)
			}
		}
	}
	return urls
}

// ValidURL checks that a WebSocket relay URL fits in a NIP-19 relay hint.
func ValidURL(raw string) bool {
	// NIP-19 stores the hint length in one byte.
	if len(raw) > 255 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && u.User == nil && u.Fragment == "" &&
		(u.Scheme == "ws" || u.Scheme == "wss")
}
