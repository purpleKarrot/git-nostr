// SPDX-License-Identifier: ISC

package repository_test

import (
	"reflect"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
	"git-nostr.dev/repository"
)

func TestResolveURLFormats(t *testing.T) {
	address := nostr.EntityPointer{
		PublicKey: nostr.Generate().Public(), Kind: nostr.KindRepositoryAnnouncement,
		Identifier: "my repo/枝?#",
	}
	npub := nip19.EncodeNpub(address.PublicKey)
	readable := "nostr://" + npub + "/my%20repo%2F%E6%9E%9D%3F%23"
	for _, raw := range []string{readable, "nostr://" + nip19.EncodePointer(address)} {
		got, err := repository.ResolveURL(t.Context(), raw)
		if err != nil || !reflect.DeepEqual(got, address) {
			t.Fatalf("repository.ResolveURL(%q) = %+v, %v; want %+v", raw, got, err, address)
		}
	}
	middle, id, _ := strings.Cut(strings.TrimPrefix(readable, repository.URLPrefix), "/")
	got, err := repository.ResolveURL(t.Context(), "nostr://"+middle+"/ws%3A%2F%2Flocalhost%3A7334/"+id)
	address.Relays = []string{"ws://localhost:7334"}
	if err != nil || !reflect.DeepEqual(got, address) {
		t.Fatalf("resolve hinted URL = %+v, %v; want %+v", got, err, address)
	}
	for _, path := range []string{"/", "/%ZZ", "/bad?query", "//repo", "/https%3A%2F%2Fexample.com/repo", "/extra/path/repo"} {
		if _, err := repository.ResolveURL(t.Context(), "nostr://"+npub+path); err == nil {
			t.Errorf("accepted malformed repository URL path %q", path)
		}
	}
}
