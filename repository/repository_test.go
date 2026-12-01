// SPDX-License-Identifier: ISC

package repository_test

import (
	"testing"

	"fiatjaf.com/nostr"
	"git-nostr.dev/repository"
)

func TestApplySeparatesUnrelatedEventsFromMalformedLinks(t *testing.T) {
	owner := (nostr.SecretKey{31: 1}).Public()
	address := nostr.EntityPointer{Kind: nostr.KindRepositoryAnnouncement, PublicKey: owner, Identifier: "project"}
	repo, err := repository.New(address.PublicKey, address.Identifier)
	if err != nil {
		t.Fatal(err)
	}
	other := address
	other.Identifier = "other"
	for _, tc := range []struct {
		name string
		kind nostr.Kind
		tags nostr.Tags
		fail bool
	}{
		{"unrelated announcement", nostr.KindRepositoryAnnouncement, nostr.Tags{{"d", other.Identifier}}, false},
		{"unrelated state", nostr.KindRepositoryState, nostr.Tags{{"d", other.Identifier}}, false},
		{"unrelated PR", nostr.KindGitPullRequest, nostr.Tags{{"a", other.AsTagReference()}}, false},
		{"unrelated update", nostr.KindGitPullRequestUpdate, nostr.Tags{{"a", other.AsTagReference()}, {"E", (nostr.ID{1}).Hex()}}, false},
		{"empty identifier", nostr.KindRepositoryAnnouncement, nostr.Tags{{"d", ""}}, true},
		{"duplicate identifiers", nostr.KindRepositoryState, nostr.Tags{{"d", address.Identifier}, {"d", other.Identifier}}, true},
		{"missing target", nostr.KindGitPullRequest, nil, true},
		{"malformed target", nostr.KindGitPullRequestUpdate, nostr.Tags{{"a", "invalid"}}, true},
		{"duplicate targets", nostr.KindGitPullRequest, nostr.Tags{{"a", address.AsTagReference()}, {"a", other.AsTagReference()}}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := repo.Apply(nostr.Event{Kind: tc.kind, PubKey: owner, Tags: tc.tags})
			if (err != nil) != tc.fail {
				t.Fatalf("Apply() = %v, want error = %v", err, tc.fail)
			}
		})
	}
	if _, ok := repo.Announcement(); ok || len(repo.Refs()) != 0 || len(repo.PullRequests()) != 0 {
		t.Fatal("an unrelated or malformed event changed repository state")
	}
}
