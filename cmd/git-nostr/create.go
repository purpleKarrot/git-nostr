// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"fmt"
	"os"

	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/hosting"
	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
)

func newCreateCommand() *cobra.Command {
	var destination string
	var interactive bool
	cmd := &cobra.Command{
		Use:   "create <repository-id> [directory]",
		Short: "Create and announce a repository",
		Args:  cobra.RangeArgs(1, 2),
		RunE: withClient(func(cmd *cobra.Command, args []string, client relay.Client) error {
			id := args[0]
			directory := id
			if len(args) == 2 {
				directory = args[1]
			}
			return create(cmd.Context(), client, id, directory, destination, interactive)
		}),
	}
	cmd.Flags().StringVar(&destination, "hosting", "", "repository host")
	cmd.Flags().BoolVarP(&interactive, "interactive", "i", false, "edit repository metadata before publishing")
	return cmd
}

func create(ctx context.Context, client relay.Client, id, directory, override string, interactive bool) error {
	if err := metadata.ValidateRepositoryName(id); err != nil {
		return err
	}

	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}

	provider, err := hosting.Resolve(ctx, override, signer, client)
	if err != nil {
		return err
	}

	repo, err := provider.Repository(id)
	if err != nil {
		return err
	}

	owner, err := signer.GetPublicKey(ctx)
	if err != nil {
		return err
	}

	gitURL := repo.Clone[0]
	if interactive {
		repo, err = metadata.Edit(ctx, repo)
		if err != nil {
			return err
		}
	}

	if err := os.Mkdir(directory, 0777); err != nil {
		return fmt.Errorf("create local directory: %w", err)
	}

	if err := git.Init(ctx, directory); err != nil {
		return fmt.Errorf("initialize Git in %q: %w", directory, err)
	}

	if err := provider.Provision(ctx, id, ""); err != nil {
		return fmt.Errorf("local repository initialized in %q; hosting provisioning failed: %w", directory, err)
	}

	if err := publish.Announcement(ctx, client, signer, repo); err != nil {
		return fmt.Errorf("local repository %q and hosted repository %s were created; announcement publication failed: %w", directory, gitURL, err)
	}

	origin := resolve.RepositoryURL(nostr.EntityPointer{
		Kind:       nostr.KindRepositoryAnnouncement,
		PublicKey:  owner,
		Identifier: id,
	})
	if err := git.AddRemote(ctx, directory, "origin", origin); err != nil {
		return fmt.Errorf("hosted repository %s was announced at %s; configure origin in %q: %w", gitURL, origin, directory, err)
	}

	return nil
}
