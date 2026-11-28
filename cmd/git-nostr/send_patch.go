// SPDX-License-Identifier: ISC

package main

import (
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
)

var sendPatchCmd = &cobra.Command{
	Use:   "send-patch (-N | <base>..<tip>)",
	Short: "Publish commits as a patch series",
	Args:  cobra.ExactArgs(1),
	RunE:  withClient(sendPatch),
}

func init() {
	sendPatchCmd.Flags().String("target", "upstream", "repository to receive the patch series")
	mainCmd.AddCommand(sendPatchCmd)
}

func normalizePatchCount(args []string) []string {
	if n := len(args); n > 1 && args[0] == "send-patch" && git.IsPatchCount(args[n-1]) &&
		!slices.Contains(args[1:n-1], "--") {
		return slices.Insert(args, n-1, "--")
	}
	return args
}

func sendPatch(cmd *cobra.Command, args []string, client relay.Client) error {
	destination, err := cmd.Flags().GetString("target")
	if err != nil {
		return err
	}

	ctx := cmd.Context()
	patches, err := git.FormatPatches(ctx, args[0])
	if err != nil {
		return err
	}

	lookup := destination
	if url, ok := git.LookupRemoteURL(ctx, destination); ok {
		lookup = url
	}

	target, err := resolve.Announcement(ctx, lookup, client)
	if err != nil {
		return err
	}

	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}

	pointer, err := publish.PatchSeries(ctx, signer, target, client, patches, func(err error) {
		fmt.Fprintln(cmd.ErrOrStderr(), err)
	})
	if err != nil {
		return err
	}

	_, err = fmt.Fprintln(cmd.OutOrStdout(), pointer)
	return err
}
