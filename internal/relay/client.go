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

const (
	connectTimeout = 5 * time.Second
	fetchTimeout   = 5 * time.Second
)

// Client fetches and publishes Nostr events through a selected set of relays.
// Clients derived from one another are used sequentially within a command.
type Client interface {
	// WithRelays creates an independent selection, using the current URLs if no supplied URLs are usable.
	WithRelays(relays []string) Client

	// RemoveRelay excludes a selected URL without closing its pooled connection.
	RemoveRelay(url string)

	// URLs returns a copy of the selected relay URLs.
	URLs() []string

	// Fetch returns verified events matching filter if any relay completes the query.
	Fetch(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error)

	// FetchEvent returns the verified event with the requested ID.
	FetchEvent(ctx context.Context, id nostr.ID) (nostr.Event, error)

	// Publish signs the event and reports accepting relays and any failures.
	Publish(ctx context.Context, signer nostr.Signer, event nostr.Event) (nostr.Event, []string, error)
}

type client struct {
	pool   *nostr.Pool
	urls   []string
	failed map[string]error
}

// NewClient uses the caller's pool and requires at least one usable relay URL.
// The pool must verify relay signatures. Leave RelayOptions.AssumeValid disabled.
func NewClient(pool *nostr.Pool, relays []string) (Client, error) {
	urls := relayURLs(relays)
	if len(urls) == 0 {
		return nil, errors.New("no relay URLs available")
	}
	return &client{pool: pool, urls: urls, failed: make(map[string]error)}, nil
}

func (c *client) WithRelays(relays []string) Client {
	urls := relayURLs(relays)
	if len(urls) == 0 {
		urls = slices.Clone(c.urls)
	}
	return &client{pool: c.pool, urls: urls, failed: c.failed}
}

func (c *client) RemoveRelay(url string) {
	c.urls = slices.DeleteFunc(c.urls, func(selected string) bool {
		return selected == url
	})
}

func (c *client) URLs() []string {
	return slices.Clone(c.urls)
}

// connect retains reachable relays and remembers failed connection attempts for
// all clients derived from this client. Connections remain owned by the pool.
func (c *client) connect(ctx context.Context) ([]*nostr.Relay, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(c.urls) == 0 {
		return nil, errors.New("no relays available")
	}

	type result struct {
		url   string
		relay *nostr.Relay
		err   error
	}
	results := make(chan result, len(c.urls))
	connectCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	for _, url := range c.urls {
		if err, failed := c.failed[url]; failed {
			results <- result{url: url, err: err}
		} else if r, ok := c.pool.Relays.Load(url); ok && r != nil && r.IsConnected() {
			results <- result{url: url, relay: r}
		} else {
			go func() {
				r, err := nostr.RelayConnect(connectCtx, url, c.pool.RelayOptions)
				results <- result{url: url, relay: r, err: err}
			}()
		}
	}

	var relays []*nostr.Relay
	var failures []error
	for range len(c.urls) {
		r := <-results
		if r.err != nil {
			if ctx.Err() == nil {
				c.failed[r.url] = r.err
				c.RemoveRelay(r.url)
			}
			failures = append(failures, fmt.Errorf("connect to %s: %w", r.url, r.err))
		} else {
			c.pool.Relays.Store(r.url, r.relay)
			relays = append(relays, r.relay)
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(relays) == 0 {
		return nil, errors.Join(failures...)
	}
	return relays, nil
}

func (c *client) Fetch(ctx context.Context, filter nostr.Filter) ([]nostr.Event, error) {
	return c.fetch(ctx, filter, false)
}

func (c *client) FetchEvent(ctx context.Context, id nostr.ID) (nostr.Event, error) {
	events, err := c.fetch(ctx, nostr.Filter{IDs: []nostr.ID{id}}, true)
	if err != nil {
		return nostr.Event{}, err
	}
	if len(events) == 0 {
		return nostr.Event{}, fmt.Errorf("verified event %s not found", id.Hex())
	}
	return events[0], nil
}

func (c *client) fetch(ctx context.Context, filter nostr.Filter, first bool) ([]nostr.Event, error) {
	relays, err := c.connect(ctx)
	if err != nil {
		return nil, err
	}
	queryCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	type result struct {
		relay  string
		events []nostr.Event
		err    error
	}
	results := make(chan result, len(relays))
	for _, r := range relays {
		go func() {
			events, err := queryRelay(queryCtx, r, filter, first)
			results <- result{r.URL, events, err}
		}()
	}

	var events []nostr.Event
	var failures []error
	seen := make(map[nostr.ID]bool)
	completed := false
	for range relays {
		r := <-results
		if err := ctx.Err(); err != nil {
			return events, err
		}
		if r.err != nil {
			failures = append(failures, fmt.Errorf("query %s: %w", r.relay, r.err))
		} else {
			completed = true
		}
		for _, event := range r.events {
			if first {
				return []nostr.Event{event}, nil
			}
			if !seen[event.ID] {
				events = append(events, event)
				seen[event.ID] = true
			}
		}
	}
	if !completed {
		return events, errors.Join(failures...)
	}
	return events, nil
}

func queryRelay(ctx context.Context, r *nostr.Relay, filter nostr.Filter, first bool) ([]nostr.Event, error) {
	sub, err := r.Subscribe(ctx, filter, nostr.SubscriptionOptions{})
	if err != nil {
		return nil, err
	}
	defer sub.Unsub()

	var events []nostr.Event
	for {
		select {
		case <-ctx.Done():
			return events, ctx.Err()
		case <-sub.Context.Done():
			if err := ctx.Err(); err != nil {
				return events, err
			}
			return events, errors.New("subscription ended before EOSE")
		case reason := <-sub.ClosedReason:
			return events, fmt.Errorf("subscription closed: %s", reason)
		case <-sub.EndOfStoredEvents:
			return events, nil
		case event, ok := <-sub.Events:
			if !ok {
				if err := ctx.Err(); err != nil {
					return events, err
				}
				return events, errors.New("subscription ended before EOSE")
			}
			if event.CheckID() && filter.Matches(event) {
				events = append(events, event)
				if first {
					return events, nil
				}
			}
		}
	}
}

func (c *client) Publish(ctx context.Context, signer nostr.Signer, event nostr.Event) (nostr.Event, []string, error) {
	if err := signer.SignEvent(ctx, &event); err != nil {
		return nostr.Event{}, nil, err
	}
	if _, err := c.connect(ctx); err != nil {
		return event, nil, err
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
