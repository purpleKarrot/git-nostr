// SPDX-License-Identifier: ISC

package settings

import (
	"context"

	"chorse.dev/walter"
)

// AssociatePullRequest appends a PR pointer to the branch's shared local configuration.
func AssociatePullRequest(ctx context.Context, repo *walter.Repository, branch, pointer string) error {
	return repo.ConfigAdd(ctx, "branch."+branch+".nostr-pr", pointer)
}

// PullRequestAssociations reads the PR pointers stored locally for a branch.
func PullRequestAssociations(ctx context.Context, repo *walter.Repository, branch string) ([]string, error) {
	return repo.ConfigGetAllLocal(ctx, "branch."+branch+".nostr-pr")
}
