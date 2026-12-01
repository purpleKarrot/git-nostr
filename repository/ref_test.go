// SPDX-License-Identifier: ISC

package repository_test

import (
	"maps"
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"git-nostr.dev/repository"
)

func TestRefsResolveOwnerState(t *testing.T) {
	owner := (nostr.SecretKey{31: 1}).Public()
	other := (nostr.SecretKey{31: 2}).Public()
	repo, err := repository.New(owner, "project")
	if err != nil {
		t.Fatal(err)
	}

	commit := strings.Repeat("a", 40)
	next := strings.Repeat("b", 64)
	state := func(author nostr.PubKey, id byte, at nostr.Timestamp, tags ...nostr.Tag) nostr.Event {
		return nostr.Event{
			Kind: nostr.KindRepositoryState, PubKey: author, ID: nostr.ID{id}, CreatedAt: at,
			Tags: append(nostr.Tags{{"d", "project"}}, tags...),
		}
	}
	apply := func(event nostr.Event) {
		t.Helper()
		if err := repo.Apply(event); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want map[string]repository.Ref) {
		t.Helper()
		if got := repo.Refs(); !maps.Equal(got, want) {
			t.Fatalf("Refs() = %+v, want %+v", got, want)
		}
	}

	check(nil)
	older := state(owner, 3, 10, nostr.Tag{"refs/heads/main", commit}, nostr.Tag{"refs/tags/v1", next},
		nostr.Tag{"HEAD", "ref: refs/heads/main"}, nostr.Tag{"refs/stage/main/head", next})
	apply(older)
	initial := map[string]repository.Ref{
		"refs/heads/main": {Commit: commit, EventID: older.ID},
		"refs/tags/v1":    {Commit: next, EventID: older.ID},
	}
	check(initial)
	delete(repo.Refs(), "refs/tags/v1")
	check(initial)

	apply(state(other, 1, 30, nostr.Tag{"refs/heads/main", next}))
	check(initial)
	newer := state(owner, 2, 10, nostr.Tag{"refs/heads/main", next})
	apply(newer)
	apply(older)
	replaced := map[string]repository.Ref{"refs/heads/main": {Commit: next, EventID: newer.ID}}
	check(replaced)

	if err := repo.Apply(state(owner, 4, 40, nostr.Tag{"refs/heads/main", "invalid"})); err == nil {
		t.Fatal("accepted a malformed branch assertion")
	}
	check(replaced)

	apply(state(owner, 5, 50))
	check(nil)
}
