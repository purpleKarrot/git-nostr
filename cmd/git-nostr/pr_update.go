// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"

	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"
)

var errPRAlreadyCurrent = errors.New("PR already points to this commit")

func newPRUpdateCommand() *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "update",
		Short: "Publish the current branch to its associated pull requests",
		Args:  cobra.NoArgs,
		RunE: withClient(func(cmd *cobra.Command, _ []string, client relay.Client) error {
			return update(cmd.Context(), client, force, cmd.OutOrStdout())
		}),
	}
	cmd.Flags().BoolVar(&force, "force", false, "allow a non-fast-forward PR update")
	return cmd
}

func update(ctx context.Context, client relay.Client, force bool, out io.Writer) error {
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
	checkTip := func(tip resolve.PullRequestTip) error {
		return checkUpdateTip(ctx, tip, commit, force)
	}
	for _, association := range associations {
		target, err := resolve.PullRequest(ctx, association, client)
		if err == nil {
			if seen[target.Root.ID] {
				continue
			}
			seen[target.Root.ID] = true
			var previous nostr.Timestamp
			previous, err = target.CheckUpdate(ctx, pubkey, client, checkTip)
			if err == nil {
				err = publish.Revision(ctx, signer, target.Root, target.Address, target.Repository, commit, source, client, previous)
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

func checkUpdateTip(ctx context.Context, tip resolve.PullRequestTip, commit string, force bool) error {
	if tip.Commit == commit {
		return errPRAlreadyCurrent
	}
	if force {
		return nil
	}
	if !git.HasCommit(ctx, tip.Commit) {
		if err := git.FetchPullRequestTip(ctx, tip.Commit, tip.Clone); err != nil {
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
