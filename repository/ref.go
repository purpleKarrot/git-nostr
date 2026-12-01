// SPDX-License-Identifier: ISC

package repository

import (
	"encoding/hex"
	"fmt"
	"maps"
	"strings"

	"fiatjaf.com/nostr"
)

// Ref identifies a Git commit and the repository state event that asserted it.
type Ref struct {
	Commit  string
	EventID nostr.ID
}

type refState struct {
	event nostr.Event
	refs  map[string]Ref
}

// Refs returns a detached map of effective Git refs keyed by full ref name.
// The baseline uses the repository owner's latest NIP-34 branch and tag state.
func (r *Repository) Refs() map[string]Ref {
	if r.refState == nil {
		return map[string]Ref{}
	}
	return maps.Clone(r.refState.refs)
}

func (r *Repository) applyRefState(event nostr.Event) error {
	if r.refState != nil && !newer(event, r.refState.event) {
		return nil
	}

	refs := make(map[string]Ref)
	for _, tag := range event.Tags {
		if len(tag) == 0 {
			continue
		}
		name := tag[0]
		if !strings.HasPrefix(name, "refs/heads/") && !strings.HasPrefix(name, "refs/tags/") {
			continue
		}
		if name == "refs/heads/" || name == "refs/tags/" {
			return fmt.Errorf("missing repository state ref name in %q", name)
		}
		if len(tag) != 2 || !validCommit(tag[1]) {
			return fmt.Errorf("invalid object ID for repository state ref %q", name)
		}
		if _, exists := refs[name]; exists {
			return fmt.Errorf("duplicate repository state ref %q", name)
		}
		refs[name] = Ref{Commit: tag[1], EventID: event.ID}
	}
	r.refState = &refState{
		event: nostr.Event{ID: event.ID, CreatedAt: event.CreatedAt},
		refs:  refs,
	}
	return nil
}

func validCommit(commit string) bool {
	if len(commit) != 40 && len(commit) != 64 {
		return false
	}
	_, err := hex.DecodeString(commit)
	return err == nil
}
