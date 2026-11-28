// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
)

func newPROpenCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "open [destination]",
		Short: "Open a pull request from the current branch",
		Args:  cobra.MaximumNArgs(1),
		RunE: withClient(func(cmd *cobra.Command, args []string, client relay.Client) error {
			destination := "upstream"
			if len(args) == 1 {
				destination = args[0]
			}
			return open(cmd.Context(), client, destination, cmd.OutOrStdout())
		}),
	}
}

func open(ctx context.Context, client relay.Client, destination string, out io.Writer) error {
	branch, commit, subject, err := git.CurrentBranchTip(ctx)
	if err != nil {
		return err
	}
	lookup := destination
	if url, err := git.RemoteURL(ctx, "", destination); err == nil {
		lookup = url
	}
	target, err := resolve.Announcement(ctx, lookup, client)
	if err != nil {
		return fmt.Errorf("resolve PR destination %q: %w", destination, err)
	}
	source, err := pullRequestSource(ctx, branch, commit, client)
	if err != nil {
		return err
	}
	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}
	pointer, publishErr := publish.PullRequest(ctx, signer, target, client, branch, commit, subject, source)
	if pointer == "" {
		return publishErr
	}
	if err := git.AssociatePullRequest(ctx, branch, pointer); err != nil {
		return errors.Join(fmt.Errorf("published PR %s, but could not associate it with %s: %w", pointer, branch, err), publishErr)
	}
	fmt.Fprintln(out, pointer)
	return publishErr
}

func pullRequestSource(ctx context.Context, branch, commit string, client relay.Client) (string, error) {
	url, err := git.RemoteURL(ctx, "", "origin")
	if err != nil {
		return "", fmt.Errorf("resolve PR source announcement: %w", err)
	}
	source, err := resolve.Announcement(ctx, url, client)
	if err != nil {
		return "", fmt.Errorf("resolve PR source announcement: %w", err)
	}
	for _, endpoint := range source.Clone {
		if git.AdvertisesCommit(ctx, endpoint, commit) {
			return endpoint, nil
		}
	}
	return "", fmt.Errorf("no announced origin clone URL advertises %s; push branch %s to origin first", commit, branch)
}
