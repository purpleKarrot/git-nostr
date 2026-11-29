// SPDX-License-Identifier: ISC

package signing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"fiatjaf.com/nostr/nip46"
	"fiatjaf.com/nostr/nip49"
	"github.com/coder/websocket"
)

// TestLoad verifies explicit keys and rejects invalid scalars without echoing credentials.
func TestLoad(t *testing.T) {
	key := nostr.Generate()
	for _, credential := range []string{nip19.EncodeNsec(key), key.Hex()} {
		t.Setenv("NOSTR_SECRET_KEY", credential)
		signer, err := Load(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		checkSignature(t, signer, key.Public())
	}
	for _, credential := range []string{
		"", "invalid-secret-fixture", nip19.EncodeNsec(nostr.SecretKey{}), strings.Repeat("f", 64),
		"bunker://invalid?secret=invalid-secret-fixture", "ncryptsec1invalid",
	} {
		t.Setenv("NOSTR_SECRET_KEY", credential)
		if _, err := Load(t.Context()); err == nil || (credential != "" && strings.Contains(err.Error(), credential)) {
			t.Fatal("expected a redacted credential error")
		}
	}
}

// TestBunker verifies signing through a local NIP-46 endpoint using the configured client key.
func TestBunker(t *testing.T) {
	key, clientKey := nostr.Generate(), nostr.Generate()
	bunker := nip46.NewStaticKeySigner(key)
	bunker.AuthorizeRequest = func(_ bool, from nostr.PubKey, _ string) bool {
		return from == clientKey.Public()
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		var subscription string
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
				subscription = msg.SubscriptionID
				eose := nostr.EOSEEnvelope{SubscriptionID: subscription}
				_ = conn.Write(ctx, websocket.MessageText, []byte(eose.String()))
			case *nostr.EventEnvelope:
				_, _, response, err := bunker.HandleRequest(ctx, msg.Event)
				if err != nil {
					t.Error(err)
					return
				}
				ack := nostr.OKEnvelope{EventID: msg.Event.ID, OK: true}
				_ = conn.Write(ctx, websocket.MessageText, []byte(ack.String()))
				reply := nostr.EventEnvelope{SubscriptionID: &subscription, Event: response}
				data, err := reply.MarshalJSON()
				if err != nil {
					t.Error(err)
					return
				}
				_ = conn.Write(ctx, websocket.MessageText, data)
			}
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("NOSTR_SECRET_KEY", "bunker://"+key.Public().Hex()+"?relay="+url.QueryEscape("ws"+strings.TrimPrefix(server.URL, "http")))
	t.Setenv("NOSTR_CLIENT_KEY", clientKey.Hex())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	signer, err := Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	checkSignature(t, signer, key.Public())
}

// TestEncryptedKey checks that one password unlocks a reusable signer.
func TestEncryptedKey(t *testing.T) {
	// The child runs Load on the terminal provided by expect.
	if want := os.Getenv("GIT_NOSTR_TEST_SIGNER"); want != "" {
		signer, err := Load(t.Context())
		if want == "wrong-password" {
			if err == nil || strings.Contains(err.Error(), os.Getenv("NOSTR_SECRET_KEY")) {
				t.Fatal("expected a redacted decryption error")
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		pubkey, err := nostr.PubKeyFromHex(want)
		if err != nil {
			t.Fatal(err)
		}
		checkSignature(t, signer, pubkey)
		checkSignature(t, signer, pubkey)
		return
	}
	expect, err := exec.LookPath("expect")
	if err != nil {
		t.Skip("interactive passphrase test requires expect")
	}
	key := nostr.Generate()
	credential, err := nip49.Encrypt(key, "test password", 10, nip49.ClientDoesNotTrackThisData)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOSTR_SECRET_KEY", credential)
	t.Setenv("GIT_NOSTR_TEST_BINARY", os.Args[0])
	for _, password := range []string{"test password", "wrong-password"} {
		want := key.Public().Hex()
		if password == "wrong-password" {
			want = password
		}
		t.Setenv("GIT_NOSTR_TEST_SIGNER", want)
		t.Setenv("GIT_NOSTR_TEST_PASSWORD", password)
		cmd := exec.CommandContext(t.Context(), expect, "-c", `
			set timeout 5
			spawn -noecho $env(GIT_NOSTR_TEST_BINARY) -test.run=^TestEncryptedKey$
			expect {
				"Nostr key password: " { send -- "$env(GIT_NOSTR_TEST_PASSWORD)\r" }
				timeout { exit 1 }
				eof { exit 1 }
			}
			expect {
				"Nostr key password: " { exit 1 }
				timeout { exit 1 }
				eof { exit [lindex [wait] 3] }
			}
		`)
		if err := cmd.Run(); err != nil {
			t.Fatalf("interactive signer check failed: %v", err)
		}
	}
}

// checkSignature verifies the signer produces a valid event for the expected public key.
func checkSignature(t *testing.T, signer nostr.Signer, want nostr.PubKey) {
	t.Helper()
	event := nostr.Event{Content: "signer test"}
	if err := signer.SignEvent(t.Context(), &event); err != nil || event.PubKey != want ||
		!event.CheckID() || !event.VerifySignature() {
		t.Fatalf("event was not signed by the expected signer: %v", err)
	}
}
