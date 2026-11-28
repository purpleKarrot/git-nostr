// SPDX-License-Identifier: ISC

package publish

import (
	"context"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/relay"
)

// State publishes the advertised branches, tags, and symbolic HEAD as signed NIP-34 state.
func State(ctx context.Context, client relay.Client, signer nostr.Signer, id string, refs []git.RemoteRef) error {
	state := nip34.RepositoryState{
		ID:       id,
		Branches: map[string]string{},
		Tags:     map[string]string{},
	}
	for _, ref := range refs {
		if ref.Name == "HEAD" {
			if branch, ok := strings.CutPrefix(ref.Target, "refs/heads/"); ok {
				state.HEAD = branch
			}
			continue
		}
		if ref.ID == "" || strings.HasSuffix(ref.Name, "^{}") {
			continue
		}
		if branch, ok := strings.CutPrefix(ref.Name, "refs/heads/"); ok {
			state.Branches[branch] = ref.ID
		} else if tag, ok := strings.CutPrefix(ref.Name, "refs/tags/"); ok {
			state.Tags[tag] = ref.ID
		}
	}
	_, _, err := client.Publish(ctx, signer, state.ToEvent())
	return err
}
