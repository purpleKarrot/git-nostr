// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"

	"chorse.dev/walter"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/repository"
)

var setPushURLCmd = &cobra.Command{
	Use:   "set-push-url <url>",
	Short: "Configure the local push URL for a Nostr origin",
	Args: func(cmd *cobra.Command, args []string) error {
		if err := cobra.ExactArgs(1)(cmd, args); err != nil {
			return err
		}
		if args[0] == "" {
			return errors.New("push URL is required")
		}
		if repository.IsNostrURL(args[0]) {
			return errors.New("push URL cannot invoke the Nostr remote helper")
		}
		return nil
	},
	RunE: withClient(setPushURL),
}

func init() {
	mainCmd.AddCommand(setPushURLCmd)
}

func setPushURL(cmd *cobra.Command, args []string, gitRepo *walter.Repository, client relay.Client) error {
	ctx := cmd.Context()
	push := args[0]
	origin, err := gitRepo.RemoteURL(ctx, "origin")
	if err != nil {
		return fmt.Errorf("read origin: %w", err)
	}
	address, err := repository.ResolveURL(ctx, origin)
	if err != nil {
		return fmt.Errorf("resolve origin: %w", err)
	}
	repo, found, err := resolve.AnnouncementAtAddress(ctx, address, client)
	if err != nil {
		return err
	}
	if !found {
		return errors.New("repository announcement not found")
	}
	if len(repo.Clone) == 0 {
		return errors.New("repository has no clone URLs")
	}
	if err := gitRepo.SetPushInsteadOf(ctx, repo.Clone, push); err != nil {
		return err
	}
	return gitRepo.ConfigUnsetAll(ctx, "remote.origin.pushurl")
}
