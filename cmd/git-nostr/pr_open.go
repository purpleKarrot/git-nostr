// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"

	"chorse.dev/walter"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/settings"
	"git-nostr.dev/internal/signing"
)

var prOpenCmd = &cobra.Command{
	Use:   "open [destination]",
	Short: "Open a pull request from the current branch",
	Args:  cobra.MaximumNArgs(1),
	RunE:  withUntrustedTransport(prOpen),
}

func prOpen(cmd *cobra.Command, args []string, gitRepo *walter.Repository, client relay.Client) error {
	destination := "upstream"
	if len(args) == 1 {
		destination = args[0]
	}
	ctx := cmd.Context()
	out := cmd.OutOrStdout()

	branch, commit, subject, err := gitRepo.CurrentBranchTip(ctx)
	if err != nil {
		return err
	}
	lookup := destination
	if url, found, err := gitRepo.LookupRemoteURL(ctx, destination); err != nil {
		return err
	} else if found {
		lookup = url
	}
	target, err := resolve.Announcement(ctx, lookup, client)
	if err != nil {
		return fmt.Errorf("resolve PR destination %q: %w", destination, err)
	}
	source, err := pullRequestSource(ctx, gitRepo, branch, commit, client)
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
	if err := settings.AssociatePullRequest(ctx, gitRepo, branch, pointer); err != nil {
		return errors.Join(fmt.Errorf("published PR %s, but could not associate it with %s: %w", pointer, branch, err), publishErr)
	}
	fmt.Fprintln(out, pointer)
	return publishErr
}

func pullRequestSource(ctx context.Context, gitRepo *walter.Repository, branch, commit string, client relay.Client) (string, error) {
	url, err := gitRepo.RemoteURL(ctx, "origin")
	if err != nil {
		return "", fmt.Errorf("resolve PR source announcement: %w", err)
	}
	source, err := resolve.Announcement(ctx, url, client)
	if err != nil {
		return "", fmt.Errorf("resolve PR source announcement: %w", err)
	}
	var failures []error
	for _, endpoint := range source.Clone {
		advertised, err := gitRepo.AdvertisesCommit(ctx, endpoint, commit)
		if err != nil {
			failures = append(failures, err)
		} else if advertised {
			return endpoint, nil
		}
	}
	if err := errors.Join(failures...); err != nil {
		return "", fmt.Errorf("read advertised origin refs: %w", err)
	}
	return "", fmt.Errorf("no announced origin clone URL advertises %s; push branch %s to origin first", commit, branch)
}
