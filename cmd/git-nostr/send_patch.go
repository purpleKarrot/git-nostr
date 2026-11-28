// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
)

func newSendPatchCommand() *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "send-patch (-N | <base>..<tip>)",
		Short: "Publish commits as a patch series",
		Args:  cobra.ExactArgs(1),
		RunE: withClient(func(cmd *cobra.Command, args []string, client relay.Client) error {
			pointer, err := sendPatch(cmd.Context(), client, target, args[0], func(err error) {
				fmt.Fprintln(cmd.ErrOrStderr(), err)
			})
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), pointer)
			return err
		}),
	}
	cmd.Flags().StringVar(&target, "target", "upstream", "repository to receive the patch series")
	return cmd
}

func normalizePatchCount(args []string) []string {
	if n := len(args); n > 1 && args[0] == "send-patch" && git.IsPatchCount(args[n-1]) &&
		!slices.Contains(args[1:n-1], "--") {
		return slices.Insert(args, n-1, "--")
	}
	return args
}

func sendPatch(ctx context.Context, client relay.Client, destination, selection string, warn func(error)) (string, error) {
	patches, err := git.FormatPatches(ctx, selection)
	if err != nil {
		return "", err
	}

	lookup := destination
	if url, err := git.RemoteURL(ctx, "", destination); err == nil {
		lookup = url
	}

	target, err := resolve.Announcement(ctx, lookup, client)
	if err != nil {
		return "", err
	}

	signer, err := signing.Load(ctx)
	if err != nil {
		return "", err
	}

	return publish.PatchSeries(ctx, signer, target, client, patches, warn)
}
