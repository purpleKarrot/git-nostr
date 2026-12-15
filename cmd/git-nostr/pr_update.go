// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/settings"
	"git-nostr.dev/internal/signing"
	"git-nostr.dev/repository"
)

var prUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Publish the current branch to its associated pull requests",
	Args:  cobra.NoArgs,
	RunE:  withUntrustedTransport(prUpdate),
}

func init() {
	prUpdateCmd.Flags().Bool("force", false, "allow a non-fast-forward PR update")
}

func prUpdate(cmd *cobra.Command, _ []string, gitRepo *walter.Repository, client relay.Client) error {
	force, err := cmd.Flags().GetBool("force")
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	out := cmd.OutOrStdout()

	branch, commit, _, err := gitRepo.CurrentBranchTip(ctx)
	if err != nil {
		return err
	}
	associations, err := settings.PullRequestAssociations(ctx, gitRepo, branch)
	if err != nil {
		return err
	}
	if len(associations) == 0 {
		return fmt.Errorf("branch %s has no PR association", branch)
	}
	source, err := pullRequestSource(ctx, gitRepo, branch, commit, client)
	if err != nil {
		return err
	}
	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}

	pubkey, err := signer.GetPublicKey(ctx)
	if err != nil {
		return err
	}

	var failures []error
	seen := make(map[nostr.ID]bool)
	for _, association := range associations {
		needsUpdate := true
		target, err := resolve.PullRequest(ctx, association, client)
		if err == nil {
			if seen[target.EventID] {
				continue
			}
			seen[target.EventID] = true
			var pr repository.PullRequest
			pr, err = target.CheckUpdate(ctx, pubkey, client)
			if err == nil {
				needsUpdate, err = checkUpdateTip(ctx, gitRepo, pr.Revision, commit, force, commandOutput(cmd))
			}
			if err == nil && needsUpdate {
				err = publish.Revision(ctx, signer, pr, target.Address, target.Repository, commit, source, client)
			}
		}
		switch {
		case err != nil:
			failures = append(failures, fmt.Errorf("update PR %s to %s: %w", association, commit, err))
		case !needsUpdate:
			fmt.Fprintf(out, "PR %s already points to %s\n", association, commit)
		default:
			fmt.Fprintf(out, "Updated PR %s to %s\n", association, commit)
		}
	}
	return errors.Join(failures...)
}

func checkUpdateTip(ctx context.Context, gitRepo *walter.Repository, tip repository.Revision, commit string, force bool, options walter.OutputOptions) (bool, error) {
	if tip.Commit == "" {
		return false, errors.New("PR tip must have a commit ID and clone URLs")
	}
	if tip.Commit == commit {
		return false, nil
	}
	if force {
		return true, nil
	}
	if err := gitRepo.FetchCommit(ctx, tip.Commit, tip.CloneURLs, options); err != nil {
		return false, fmt.Errorf("fetch current PR tip for ancestry check: %w", err)
	}
	ancestor, err := gitRepo.IsAncestor(ctx, tip.Commit, commit)
	if err != nil {
		return false, err
	}
	if !ancestor {
		return false, errors.New("update is not a fast-forward; use --force to replace the current PR tip")
	}
	return true, nil
}
