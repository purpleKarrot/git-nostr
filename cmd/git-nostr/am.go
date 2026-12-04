// SPDX-License-Identifier: ISC

package main

import (
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
)

var amCmd = &cobra.Command{
	Use:   "am <nevent>",
	Short: "Fetch and apply a patch series",
	Args:  cobra.ExactArgs(1),
	RunE:  withClient(am),
}

func init() {
	mainCmd.AddCommand(amCmd)
}

func am(cmd *cobra.Command, args []string, client relay.Client) error {
	ctx := cmd.Context()

	patches, err := resolve.PatchSeries(ctx, args[0], client)
	if err != nil {
		return err
	}

	return git.ApplyPatches(ctx, patches, commandOutput(cmd))
}
