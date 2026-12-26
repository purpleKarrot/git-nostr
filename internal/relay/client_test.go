// SPDX-License-Identifier: ISC

package relay

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/keyer"
	"github.com/coder/websocket"
)

// TestSelection checks independent hint selections and the NIP-19 length limit.
func TestSelection(t *testing.T) {
	const base = "wss://relay.example"
	longest := base + "/" + strings.Repeat("a", 254-len(base))
	client := NewClient(nil, []string{base, base + "/", "invalid", longest + "a"}, nil)
	reader := client.WithRelays([]string{longest})
	if !slices.Equal(reader.URLs(), []string{longest, base}) {
		t.Fatalf("extended selection = %v", reader.URLs())
	}
	reader.RemoveRelay(base)
	if !slices.Equal(reader.URLs(), []string{longest}) || !slices.Equal(client.URLs(), []string{base}) {
		t.Fatal("removing a relay changed the wrong selection")
	}
}

// TestRelayOutcomes checks ID validation, query rejections and publication acknowledgements.
func TestRelayOutcomes(t *testing.T) {
	pool := nostr.NewPool()
	defer pool.Close("test finished")
	event := nostr.Event{Kind: 1, Content: "signed"}
	if err := event.Sign(nostr.Generate()); err != nil {
		t.Fatal(err)
	}
	badID := event
	badID.ID[0] ^= 1
	healthy := serveRelay(t, badID, event)
	rejected := serveRelay(t)
	rejection := make(chan struct{}, 1)
	failed := NewClient(pool, []string{rejected}, func(format string, args ...any) {
		if strings.Contains(fmt.Sprintf(format, args...), rejected+" CLOSED: blocked: test") {
			rejection <- struct{}{}
		}
	})
	client := failed.WithRelays([]string{healthy})
	ctx := t.Context()
	if events, err := client.Fetch(ctx, nostr.Filter{}); err != nil || len(events) != 1 || events[0].ID != event.ID {
		t.Fatalf("verified events = %v, %v", events, err)
	}
	select {
	case <-rejection:
	case <-time.After(time.Second):
		t.Fatal("missing relay rejection")
	}
	if _, err := client.FetchEvent(ctx, badID.ID); err == nil {
		t.Fatal("accepted an invalid ID")
	}
	signer := keyer.NewPlainKeySigner(nostr.Generate())
	if _, accepted, err := client.Publish(ctx, signer, event); err != nil || !slices.Equal(accepted, []string{healthy}) {
		t.Fatalf("accepted = %v, %v", accepted, err)
	}
	if _, _, err := failed.Publish(ctx, signer, event); err == nil {
		t.Fatal("publication succeeded without an acknowledgement")
	}
}

// serveRelay serves the supplied history or rejects requests when no history is supplied.
func serveRelay(t *testing.T, history ...nostr.Event) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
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
				if history == nil {
					closed := nostr.ClosedEnvelope{SubscriptionID: msg.SubscriptionID, Reason: "blocked: test"}
					_ = conn.Write(ctx, websocket.MessageText, []byte(closed.String()))
					continue
				}
				for _, event := range history {
					reply := nostr.EventEnvelope{SubscriptionID: &msg.SubscriptionID, Event: event}
					data, err := reply.MarshalJSON()
					if err != nil {
						t.Error(err)
						return
					}
					if conn.Write(ctx, websocket.MessageText, data) != nil {
						return
					}
				}
				eose := nostr.EOSEEnvelope{SubscriptionID: msg.SubscriptionID}
				_ = conn.Write(ctx, websocket.MessageText, []byte(eose.String()))
			case *nostr.EventEnvelope:
				ack := nostr.OKEnvelope{EventID: msg.Event.ID, OK: history != nil}
				_ = conn.Write(ctx, websocket.MessageText, []byte(ack.String()))
			}
		}
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http")
}
