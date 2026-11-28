// SPDX-License-Identifier: ISC

package main

import (
	"context"

	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
)

func newAmCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "am <nevent>",
		Short: "Fetch and apply a patch series",
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, args []string, client relay.Client) error {
			return am(cmd.Context(), client, args[0])
		}),
	}
}

func am(ctx context.Context, client relay.Client, nevent string) error {
	patches, err := resolve.PatchSeries(ctx, nevent, client)
	if err != nil {
		return err
	}
	return git.ApplyPatches(ctx, patches)
}
