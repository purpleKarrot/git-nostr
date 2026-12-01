// SPDX-License-Identifier: ISC

package repository_test

import (
	"strings"
	"testing"

	"fiatjaf.com/nostr"
	"git-nostr.dev/repository"
)

func TestPullRequestsIgnoreNonstandardGrants(t *testing.T) {
	owner := nostr.SecretKey{31: 1}
	author := nostr.SecretKey{31: 2}
	delegate := nostr.SecretKey{31: 3}
	maintainer := nostr.SecretKey{31: 4}
	pointer := nostr.EntityPointer{Kind: nostr.KindRepositoryAnnouncement, PublicKey: owner.Public(), Identifier: "project"}
	address := pointer.AsTagReference()
	repo, err := repository.New(pointer.PublicKey, pointer.Identifier)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(key nostr.SecretKey, kind nostr.Kind, at nostr.Timestamp, tags nostr.Tags) nostr.Event {
		t.Helper()
		event := nostr.Event{Kind: kind, CreatedAt: at, Tags: tags}
		if err := event.Sign(key); err != nil {
			t.Fatal(err)
		}
		return event
	}
	apply := func(event nostr.Event) {
		t.Helper()
		if !event.CheckID() || !event.VerifySignature() {
			t.Fatal("invalid signed fixture")
		}
		if err := repo.Apply(event); err != nil {
			t.Fatal(err)
		}
	}
	root := sign(author, nostr.KindGitPullRequest, 10, nostr.Tags{
		{"a", address}, {"c", strings.Repeat("a", 40)}, {"clone", "https://git.example/original"},
	})
	update := func(key nostr.SecretKey, digit string, timestamp nostr.Timestamp) nostr.Event {
		return sign(key, nostr.KindGitPullRequestUpdate, timestamp, nostr.Tags{
			{"a", address}, {"E", root.ID.Hex()}, {"P", author.Public().Hex()},
			{"c", strings.Repeat(digit, 40)}, {"clone", "https://git.example/update"},
		})
	}
	apply(update(delegate, "b", 25))
	apply(update(maintainer, "d", 25))
	authorUpdate := update(author, "c", 20)
	ownerUpdate := update(owner, "e", 20)
	apply(authorUpdate)
	apply(ownerUpdate)
	maintainerStatus := sign(maintainer, nostr.KindStatusDraft, 30, nostr.Tags{{"e", root.ID.Hex(), "", "root"}})
	apply(maintainerStatus)
	apply(sign(delegate, nostr.KindStatusClosed, 35, nostr.Tags{{"e", root.ID.Hex(), "", "root"}}))
	if len(repo.PullRequests()) != 0 {
		t.Fatal("an update or a status created a PR without its original event")
	}
	apply(root)

	wantRevision := min(authorUpdate.ID.Hex(), ownerUpdate.ID.Hex())
	before := repo.PullRequests()[root.ID]
	if before.Author != author.Public() || before.CreatedAt != root.CreatedAt ||
		before.Revision.EventID.Hex() != wantRevision || before.Revision.CreatedAt != authorUpdate.CreatedAt ||
		before.Status != (repository.Status{Kind: nostr.KindStatusOpen, CreatedAt: root.CreatedAt}) {
		t.Fatalf("PR before announcement = %+v", before)
	}

	apply(sign(owner, nostr.KindRepositoryAnnouncement, 40, nostr.Tags{
		{"d", "project"}, {"maintainers", maintainer.Public().Hex()}, {"permissions", "1"},
		{"permission", delegate.Public().Hex(), "update-pr", "*"},
		{"permission", delegate.Public().Hex(), "set-status", "lifecycle"},
	}))
	effective := repo.PullRequests()[root.ID]
	if effective.CreatedAt != root.CreatedAt || effective.Revision.EventID.Hex() != wantRevision ||
		effective.Status != (repository.Status{
			Kind: nostr.KindStatusDraft, EventID: maintainerStatus.ID, CreatedAt: maintainerStatus.CreatedAt,
		}) {
		t.Fatalf("PR after announcement = %+v", effective)
	}
	if repo.CanUpdatePR(root.ID, delegate.Public()) || repo.CanUpdatePR(root.ID, maintainer.Public()) ||
		!repo.CanUpdatePR(root.ID, author.Public()) || !repo.CanUpdatePR(root.ID, owner.Public()) {
		t.Fatal("only the PR author and repository owner may update its revision")
	}

	effective.Revision.CloneURLs[0] = "modified"
	if repo.PullRequests()[root.ID].Revision.CloneURLs[0] != "https://git.example/update" {
		t.Fatal("observer returned a slice that aliases repository state")
	}
}
