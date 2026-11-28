// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
)

func newPRCheckoutCommand() *cobra.Command {
	var branch string
	cmd := &cobra.Command{
		Use:   "checkout <nevent>",
		Short: "Check out an existing pull request",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.ExactArgs(1)(cmd, args); err != nil {
				return err
			}
			if args[0] == "" {
				return errors.New("nevent is required")
			}
			if cmd.Flags().Changed("branch") && branch == "" {
				return errors.New("--branch requires a name")
			}
			return nil
		},
		RunE: withClient(func(cmd *cobra.Command, args []string, client relay.Client) error {
			return checkout(cmd.Context(), client, args[0], branch)
		}),
	}
	cmd.Flags().StringVar(&branch, "branch", "", "name the new checkout branch")
	return cmd
}

func checkout(ctx context.Context, client relay.Client, nevent, branch string) error {
	revision, err := resolve.Revision(ctx, nevent, client)
	if err != nil {
		return err
	}
	if branch == "" {
		branch = revision.BranchName
		if branch == "" {
			branch = "pr-" + revision.ID.Hex()[:8]
		}
	}
	if err := git.FetchPullRequestTip(ctx, revision.Commit, revision.Clone); err != nil {
		return err
	}
	if err := git.CheckoutNewBranch(ctx, branch, revision.Commit); err != nil {
		return err
	}
	if err := git.AssociatePullRequest(ctx, branch, nevent); err != nil {
		return fmt.Errorf("checked out %s, but could not associate it with the PR: %w", branch, err)
	}
	return nil
}
