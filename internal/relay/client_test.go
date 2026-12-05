// SPDX-License-Identifier: ISC

package relay

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/keyer"
	"github.com/coder/websocket"
)

func TestRelayDiagnostic(t *testing.T) {
	var output strings.Builder
	c := client{log: func(format string, args ...any) {
		fmt.Fprintf(&output, format, args...)
	}}
	err := fmt.Errorf("opening websocket: %w", fmt.Errorf("handshake: %w", context.DeadlineExceeded))
	c.report("connecting to", "wss://nos.lol", "ok.", err)
	if got, want := output.String(), "connecting to nos.lol... context deadline exceeded.\n"; got != want {
		t.Fatalf("diagnostic = %q, want %q", got, want)
	}
}

// TestClient verifies relay selection, shared connections, and request deadlines.
func TestClient(t *testing.T) {
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	const prefix = "wss://relay.example/"
	longest := prefix + strings.Repeat("a", 255-len(prefix))
	if !ValidURL(longest) {
		t.Fatal("rejected a 255-byte relay URL")
	}
	for _, urls := range [][]string{nil, {"invalid", "https://relay.example"}, {longest + "a"}} {
		client := NewClient(pool, urls, nil)
		if len(client.URLs()) != 0 {
			t.Fatalf("NewClient(%v) selected %v", urls, client.URLs())
		}
		if _, err := client.Fetch(t.Context(), nostr.Filter{}); err == nil {
			t.Fatal("expected an error when querying without relays")
		}
	}
	first, firstConnections := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1, Content: "first"})
	second, secondConnections := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1, Content: "second"})
	stalled, _ := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1})
	filter := nostr.Filter{Kinds: []nostr.Kind{1}}
	hinted := NewClient(pool, nil, nil).WithRelays([]string{first})
	if events, err := hinted.Fetch(t.Context(), filter); err != nil || len(events) != 1 {
		t.Fatalf("hint-only Fetch = %v, %v", events, err)
	}
	client := NewClient(pool, []string{first, second, first + "/", "invalid"}, nil)
	selection := client.WithRelays([]string{second + "/", "invalid", first})
	if !slices.Equal(selection.URLs(), []string{second, first}) {
		t.Fatalf("extended selection = %v", selection.URLs())
	}
	if !slices.Equal(client.WithRelays([]string{stalled}).URLs(), []string{stalled, first, second}) {
		t.Fatal("supplied relays must extend the selection")
	}
	selection.RemoveRelay(first)
	if len(selection.URLs()) != 1 || len(client.URLs()) != 2 {
		t.Fatal("removing a relay must not change the parent selection")
	}
	events, err := client.Fetch(context.Background(), filter)
	if err != nil || len(events) != 2 || events[0].Content == events[1].Content {
		t.Fatalf("Fetch = %v, %v", events, err)
	}
	signer := keyer.NewPlainKeySigner(nostr.Generate())
	if _, accepted, err := client.Publish(t.Context(), signer, nostr.Event{Kind: 1, Content: "published"}); err != nil || len(accepted) != 2 {
		t.Fatalf("Publish accepted by %v: %v", accepted, err)
	}
	if got, err := client.Fetch(context.Background(), filter); err != nil || len(got) != 2 {
		t.Fatalf("repeat Fetch = %v, %v", got, err)
	}
	reader := client.WithRelays(nil)
	reader.RemoveRelay(second)
	selected, err := reader.Fetch(t.Context(), filter)
	if err != nil || len(selected) != 1 || selected[0].Content != "first" {
		t.Fatalf("sub-client Fetch = %v, %v", selected, err)
	}
	if firstConnections.Load() != 1 || secondConnections.Load() != 1 {
		t.Fatalf("connections per relay = %d, %d; want one each", firstConnections.Load(), secondConnections.Load())
	}
	eventCtx, cancelEvent := context.WithTimeout(t.Context(), time.Second)
	defer cancelEvent()
	exact := client.WithRelays([]string{first, stalled})
	want := selected[0].ID
	got, err := exact.FetchEvent(eventCtx, want)
	if err != nil || got.ID != want || eventCtx.Err() != nil {
		t.Fatalf("FetchEvent with a stalled relay = %s, %v (context: %v)", got.ID.Hex(), err, eventCtx.Err())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	stalledClient := client.WithRelays([]string{stalled})
	stalledClient.RemoveRelay(first)
	stalledClient.RemoveRelay(second)
	if _, err := stalledClient.Fetch(ctx, filter); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stalled Fetch = %v", err)
	}
}

// TestUnavailableRelay checks that connection failures are shared between selections.
func TestUnavailableRelay(t *testing.T) {
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	var attempts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	unavailable := "ws" + strings.TrimPrefix(server.URL, "http")
	healthy, _ := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1, Content: "healthy"})
	client := NewClient(pool, []string{unavailable, healthy}, nil)

	events, err := client.WithRelays(nil).Fetch(t.Context(), nostr.Filter{Kinds: []nostr.Kind{1}})
	if err != nil || len(events) != 1 {
		t.Fatalf("Fetch = %v, %v", events, err)
	}
	events, err = client.WithRelays(nil).Fetch(t.Context(), nostr.Filter{Kinds: []nostr.Kind{42}})
	if err != nil || len(events) != 0 {
		t.Fatalf("empty Fetch = %v, %v", events, err)
	}
	reader := client.WithRelays(nil)
	reader.RemoveRelay(healthy)
	if _, err := reader.Fetch(t.Context(), nostr.Filter{}); err == nil {
		t.Fatal("expected failure when no relay is reachable")
	}
	if attempts.Load() != 1 || len(client.URLs()) != 2 {
		t.Fatalf("connection attempts = %d, original selection = %v", attempts.Load(), client.URLs())
	}
}

func TestPartialPublish(t *testing.T) {
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	healthy, _ := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1, Content: "healthy"})
	rejecting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			message, err := nostr.ParseMessage(string(data))
			if err != nil {
				return
			}
			if msg, ok := message.(*nostr.EventEnvelope); ok {
				ack := nostr.OKEnvelope{EventID: msg.Event.ID, OK: false, Reason: "blocked: test"}
				if err := conn.Write(r.Context(), websocket.MessageText, []byte(ack.String())); err != nil {
					return
				}
			}
		}
	}))
	defer rejecting.Close()
	rejected := "ws" + strings.TrimPrefix(rejecting.URL, "http")
	var diagnostics strings.Builder
	client := NewClient(pool, []string{healthy, rejected}, func(format string, args ...any) {
		fmt.Fprintf(&diagnostics, format, args...)
	})
	signer := keyer.NewPlainKeySigner(nostr.Generate())
	_, accepted, err := client.Publish(t.Context(), signer, nostr.Event{Kind: 1, Content: "published"})
	if err != nil || len(accepted) != 1 || accepted[0] != healthy {
		t.Fatalf("Publish = %v, %v", accepted, err)
	}
	for _, expected := range []string{"connecting to " + strings.TrimPrefix(healthy, "ws://") + "... ok.",
		"publishing to " + strings.TrimPrefix(healthy, "ws://") + "... success.", "blocked: test"} {
		if !strings.Contains(diagnostics.String(), expected) {
			t.Errorf("missing diagnostic %q in %q", expected, diagnostics.String())
		}
	}
	if len(client.URLs()) != 2 {
		t.Fatal("publication rejection must not remove a relay from the client")
	}
	publisher := client.WithRelays(nil)
	publisher.RemoveRelay(healthy)
	if _, accepted, err := publisher.Publish(t.Context(), signer, nostr.Event{Kind: 1, Content: "rejected"}); err == nil || len(accepted) != 0 {
		t.Fatalf("rejected Publish = %v, %v", accepted, err)
	}
}

// TestPartialFetch checks that a stalled subscription does not invalidate a completed one.
func TestPartialFetch(t *testing.T) {
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	healthy, _ := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1, Content: "healthy"})
	stalled, _ := testRelay(t, nostr.Generate(), nostr.Event{Kind: 1})
	client := NewClient(pool, []string{healthy, stalled}, nil)
	events, err := client.Fetch(t.Context(), nostr.Filter{Kinds: []nostr.Kind{1}})
	if err != nil || len(events) != 1 {
		t.Fatalf("Fetch = %v, %v", events, err)
	}
}

// TestClientRejectsInvalidEvents checks ID and signature validation on relay responses.
func TestClientRejectsInvalidEvents(t *testing.T) {
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	event := nostr.Event{Kind: 1, Content: "signed"}
	if err := event.Sign(nostr.Generate()); err != nil {
		t.Fatal(err)
	}
	badID, badSignature := event, event
	badID.ID[0] ^= 1
	badSignature.Sig[0] ^= 1
	for _, invalid := range []nostr.Event{badID, badSignature} {
		url, _ := serveRelay(t, invalid)
		client := NewClient(pool, []string{url}, nil)
		if events, err := client.Fetch(t.Context(), nostr.Filter{Kinds: []nostr.Kind{1}}); err != nil || len(events) != 0 {
			t.Fatalf("Fetch returned invalid events: %v, %v", events, err)
		}
		if _, err := client.FetchEvent(t.Context(), invalid.ID); err == nil {
			t.Fatal("FetchEvent accepted an invalid event")
		}
	}
}

func testRelay(t *testing.T, key nostr.SecretKey, event nostr.Event) (string, *atomic.Int32) {
	t.Helper()
	if err := event.Sign(key); err != nil {
		t.Fatal(err)
	}
	return serveRelay(t, event)
}

func serveRelay(t *testing.T, event nostr.Event) (string, *atomic.Int32) {
	t.Helper()
	var connections atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		connections.Add(1)
		defer conn.CloseNow()
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			message, err := nostr.ParseMessage(string(data))
			if err != nil {
				t.Error(err)
				return
			}
			switch msg := message.(type) {
			case *nostr.ReqEnvelope:
				if event.Content == "" {
					continue
				}
				reply := nostr.EventEnvelope{SubscriptionID: &msg.SubscriptionID, Event: event}
				data, err := reply.MarshalJSON()
				if err != nil {
					t.Error(err)
					return
				}
				if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
					return
				}
				eose := nostr.EOSEEnvelope{SubscriptionID: msg.SubscriptionID}
				_ = conn.Write(ctx, websocket.MessageText, []byte(eose.String()))
			case *nostr.EventEnvelope:
				ack := nostr.OKEnvelope{EventID: msg.Event.ID, OK: msg.Event.VerifySignature()}
				_ = conn.Write(ctx, websocket.MessageText, []byte(ack.String()))
			}
		}
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http"), &connections
}
