// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"

	"chorse.dev/walter"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/settings"
)

var prCheckoutCmd = &cobra.Command{
	Use:   "checkout <nevent>",
	Short: "Check out an existing pull request",
	Args: func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(1)(cmd, args); err != nil {
			return err
		}
		if args[0] == "" {
			return errors.New("nevent is required")
		}
		if cmd.Flags().Changed("branch") {
			branch, err := cmd.Flags().GetString("branch")
			if err != nil {
				return err
			}
			if branch == "" {
				return errors.New("--branch requires a name")
			}
		}
		return nil
	},
	RunE: withUntrustedTransport(prCheckout),
}

func init() {
	prCheckoutCmd.Flags().String("branch", "", "name the new checkout branch")
}

func prCheckout(cmd *cobra.Command, args []string, gitRepo *walter.Repository, client relay.Client) error {
	branch, err := cmd.Flags().GetString("branch")
	if err != nil {
		return err
	}

	ctx := cmd.Context()
	nevent := args[0]

	revision, err := resolve.Revision(ctx, nevent, client)
	if err != nil {
		return err
	}

	if branch == "" {
		branch = revision.BranchName
		if branch == "" {
			branch = "pr-" + revision.EventID.Hex()[:8]
		}
	}

	if err := gitRepo.FetchCommit(ctx, revision.Revision.Commit, revision.Revision.CloneURLs, commandOutput(cmd)); err != nil {
		return err
	}

	if err := gitRepo.CheckoutNewBranch(ctx, branch, revision.Revision.Commit); err != nil {
		return err
	}

	if err := settings.AssociatePullRequest(ctx, gitRepo, branch, nevent); err != nil {
		return fmt.Errorf("checked out %s, but could not associate it with the PR: %w", branch, err)
	}

	return nil
}
