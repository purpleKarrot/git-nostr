// SPDX-License-Identifier: ISC

// Package relay sends and receives Nostr events through a selected set of relays.
package relay

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"

	"fiatjaf.com/nostr"
)

// Client fetches and publishes Nostr events through a selected set of relays.
// Clients derived from one another are used sequentially within a command.
type Client interface {
	// WithRelays creates an independent selection with supplied relays followed by current relays.
	WithRelays(relays []string) Client

	// RemoveRelay excludes a selected URL without closing its pooled connection.
	RemoveRelay(url string)

	// URLs returns a copy of the selected relay URLs.
	URLs() []string

	// Fetch returns verified events matching filter from the pool.
	Fetch(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error)

	// FetchEvent returns the verified event with the requested ID.
	FetchEvent(ctx context.Context, id nostr.ID) (nostr.Event, error)

	// Publish signs the event and succeeds if any relay accepts it.
	// The returned URLs identify the relays that acknowledged the event.
	Publish(ctx context.Context, signer nostr.Signer, event nostr.Event) (nostr.Event, []string, error)
}

type client struct {
	pool *nostr.Pool
	urls []string
	log  func(string, ...any)
}

// NewClient uses the caller's pool. The initial relay selection may be empty.
// log may receive concurrent diagnostics, including after Fetch returns. Nil suppresses them.
func NewClient(pool *nostr.Pool, relays []string, log func(string, ...any)) Client {
	if log == nil {
		log = func(string, ...any) {}
	}
	return &client{pool: pool, urls: relayURLs(relays), log: log}
}

// WithRelays prepends hints to the current selection.
func (c *client) WithRelays(relays []string) Client {
	urls := nostr.AppendUnique(relayURLs(relays), c.urls...)
	return &client{pool: c.pool, urls: urls, log: c.log}
}

// RemoveRelay removes a URL from this selection.
func (c *client) RemoveRelay(url string) {
	if i := slices.Index(c.urls, url); i >= 0 {
		c.urls = slices.Delete(c.urls, i, i+1)
	}
}

// URLs copies the selection.
func (c *client) URLs() []string {
	return slices.Clone(c.urls)
}

// Fetch collects the pool's deduplicated results.
func (c *client) Fetch(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	c.log("querying %v\n", c.urls)
	results, closed := c.pool.FetchManyNotifyClosed(ctx, c.urls, filter, nostr.SubscriptionOptions{})
	go func() {
		for rejection := range closed {
			if !rejection.HandledAuth {
				c.log("%s CLOSED: %s\n", rejection.Relay.URL, rejection.Reason)
			}
		}
	}()
	var events []nostr.Event
	for result := range results {
		if result.CheckID() {
			events = append(events, result.Event)
		}
	}
	c.log("verified events received: %d\n", len(events))
	if len(events) == 0 {
		return nil, ctx.Err()
	}
	return events, nil
}

// FetchEvent verifies the first result returned by the pool.
func (c *client) FetchEvent(ctx context.Context, id nostr.ID) (nostr.Event, error) {
	c.log("querying %v for %s\n", c.urls, id.Hex())
	filter := nostr.Filter{IDs: []nostr.ID{id}}
	result := c.pool.QuerySingle(ctx, c.urls, filter, nostr.SubscriptionOptions{})
	if result != nil && result.CheckID() {
		c.log("received event from %s\n", result.Relay.URL)
		return result.Event, nil
	}
	if err := ctx.Err(); err != nil {
		return nostr.Event{}, err
	}
	return nostr.Event{}, fmt.Errorf("verified event %s not found", id.Hex())
}

// Publish signs once and returns the relays that accepted the event.
func (c *client) Publish(ctx context.Context, signer nostr.Signer, event nostr.Event) (nostr.Event, []string, error) {
	if err := signer.SignEvent(ctx, &event); err != nil {
		return nostr.Event{}, nil, err
	}

	var accepted []string
	for result := range c.pool.PublishMany(ctx, c.urls, event) {
		if result.Error == nil {
			accepted = append(accepted, result.RelayURL)
			c.log("publish %s: accepted\n", result.RelayURL)
		} else {
			c.log("publish %s: %v\n", result.RelayURL, result.Error)
		}
	}
	if len(accepted) == 0 {
		if err := ctx.Err(); err != nil {
			return event, nil, err
		}
		return event, nil, errors.New("no relay accepted the event")
	}
	return event, accepted, nil
}

// relayURLs normalizes and deduplicates valid URLs in selection order.
func relayURLs(relays []string) []string {
	var urls []string
	for _, relay := range relays {
		if !ValidURL(relay) {
			continue
		}
		if normalized := nostr.NormalizeURL(relay); ValidURL(normalized) {
			urls = nostr.AppendUnique(urls, normalized)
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
