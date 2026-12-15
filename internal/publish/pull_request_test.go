// SPDX-License-Identifier: ISC

package publish

import (
	"testing"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

func TestPullRequestEventUsesCurrentTime(t *testing.T) {
	before := nostr.Now()
	event := pullRequestEvent(nip34.Repository{ID: "project"}, "topic",
		"0123456789abcdef0123456789abcdef01234567", "Proposed change", "https://git.example/project")
	after := nostr.Now()
	if event.CreatedAt < before || event.CreatedAt > after {
		t.Fatalf("PR creation timestamp = %d, want a timestamp from %d through %d", event.CreatedAt, before, after)
	}
}
