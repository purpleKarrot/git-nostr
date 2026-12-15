// SPDX-License-Identifier: ISC

package main

import (
	"chorse.dev/walter"
	"github.com/spf13/cobra"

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

func am(cmd *cobra.Command, args []string, gitRepo *walter.Repository, client relay.Client) error {
	ctx := cmd.Context()

	patches, err := resolve.PatchSeries(ctx, args[0], client)
	if err != nil {
		return err
	}

	return gitRepo.ApplyPatches(ctx, patches, commandOutput(cmd))
}
