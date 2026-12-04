// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
	"git-nostr.dev/repository"
)

var announceCmd = &cobra.Command{
	Use:   "announce",
	Short: "Edit and republish the announcement for origin",
	Args:  cobra.NoArgs,
	RunE:  withClient(announce),
}

func init() {
	mainCmd.AddCommand(announceCmd)
}

func announce(cmd *cobra.Command, _ []string, client relay.Client) error {
	ctx := cmd.Context()

	origin, err := git.RemoteURL(ctx, "", "origin")
	if err != nil {
		return fmt.Errorf("read origin: %w", err)
	}

	address, err := repository.ResolveURL(ctx, origin)
	if err != nil {
		return fmt.Errorf("resolve origin: %w", err)
	}

	current, found, err := resolve.AnnouncementAtAddress(ctx, address, client)
	if err != nil {
		return err
	} else if !found {
		return errors.New("repository announcement not found")
	}

	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}

	owner, err := signer.GetPublicKey(ctx)
	if err != nil {
		return err
	}

	if current.PubKey != owner {
		return errors.New("only the repository announcement author can update its metadata")
	}

	draft, err := metadata.Edit(ctx, current)
	if err != nil {
		return err
	}

	draft.Relays = client.WithRelays(draft.Relays).URLs()

	// maybe support a `--force` or `--always` option?
	if reflect.DeepEqual(current, draft) {
		return nil
	}

	return publish.Announcement(ctx, client, signer, draft)
}
