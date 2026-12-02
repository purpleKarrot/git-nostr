// SPDX-License-Identifier: ISC

package resolve

import (
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

var fixtureRepositoryOwner = (nostr.SecretKey{31: 1}).Public()

func TestRepositoryURL(t *testing.T) {
	address := nostr.EntityPointer{
		PublicKey: nostr.Generate().Public(), Kind: nostr.KindRepositoryAnnouncement,
		Identifier: "my repo/枝?#",
	}
	npub := nip19.EncodeNpub(address.PublicKey)
	readable := "nostr://" + npub + "/my%20repo%2F%E6%9E%9D%3F%23"
	if got := RepositoryURL(address); got != readable {
		t.Fatalf("RepositoryURL = %q, want %q", got, readable)
	}
}
