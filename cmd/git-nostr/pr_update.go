// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
	"git-nostr.dev/repository"

	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"
)

var errPRAlreadyCurrent = errors.New("PR already points to this commit")

var prUpdateCmd = &cobra.Command{
	Use:   "update",
	Short: "Publish the current branch to its associated pull requests",
	Args:  cobra.NoArgs,
	RunE:  withClient(prUpdate),
}

func init() {
	prUpdateCmd.Flags().Bool("force", false, "allow a non-fast-forward PR update")
}

func prUpdate(cmd *cobra.Command, _ []string, client relay.Client) error {
	force, err := cmd.Flags().GetBool("force")
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	out := cmd.OutOrStdout()

	branch, commit, _, err := git.CurrentBranchTip(ctx)
	if err != nil {
		return err
	}
	associations, err := git.PullRequestAssociations(ctx, branch)
	if err != nil {
		return err
	}
	if len(associations) == 0 {
		return fmt.Errorf("branch %s has no PR association", branch)
	}
	source, err := pullRequestSource(ctx, branch, commit, client)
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
		target, err := resolve.PullRequest(ctx, association, client)
		if err == nil {
			if seen[target.EventID] {
				continue
			}
			seen[target.EventID] = true
			var pr repository.PullRequest
			pr, err = target.CheckUpdate(ctx, pubkey, client)
			if err == nil {
				err = checkUpdateTip(ctx, pr.Revision, commit, force, commandOutput(cmd))
			}
			if err == nil {
				err = publish.Revision(ctx, signer, pr, target.Address, target.Repository, commit, source, client)
			}
		}
		switch {
		case errors.Is(err, errPRAlreadyCurrent):
			fmt.Fprintf(out, "PR %s already points to %s\n", association, commit)
		case err != nil:
			failures = append(failures, fmt.Errorf("update PR %s to %s: %w", association, commit, err))
		default:
			fmt.Fprintf(out, "Updated PR %s to %s\n", association, commit)
		}
	}
	return errors.Join(failures...)
}

func checkUpdateTip(ctx context.Context, tip repository.Revision, commit string, force bool, options git.OutputOptions) error {
	if tip.Commit == "" {
		return errors.New("PR tip must have a commit ID and clone URLs")
	}
	if tip.Commit == commit {
		return errPRAlreadyCurrent
	}
	if force {
		return nil
	}
	if !git.HasCommit(ctx, tip.Commit) {
		if err := git.FetchPullRequestTip(ctx, tip.Commit, tip.CloneURLs, options); err != nil {
			return fmt.Errorf("fetch current PR tip for ancestry check: %w", err)
		}
	}
	ancestor, err := git.IsAncestor(ctx, tip.Commit, commit)
	if err != nil {
		return err
	}
	if !ancestor {
		return errors.New("update is not a fast-forward; use --force to replace the current PR tip")
	}
	return nil
}
