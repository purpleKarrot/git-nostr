// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"
	"os"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/hosting"
	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
)

var createCmd = &cobra.Command{
	Use:   "create <repository-id> [directory]",
	Short: "Create and announce a repository",
	Args:  cobra.RangeArgs(1, 2),
	RunE:  withClient(create),
}

func init() {
	createCmd.Flags().String("hosting", "", "repository host")
	createCmd.Flags().BoolP("interactive", "i", false, "edit repository metadata before publishing")
	mainCmd.AddCommand(createCmd)
}

func create(cmd *cobra.Command, args []string, gitRepo *walter.Repository, client relay.Client) error {
	if len(client.URLs()) == 0 {
		return errors.New("configure at least one relay with nostr.relay")
	}

	override, err := cmd.Flags().GetString("hosting")
	if err != nil {
		return err
	}

	interactive, err := cmd.Flags().GetBool("interactive")
	if err != nil {
		return err
	}

	id := args[0]
	directory := id
	if len(args) == 2 {
		directory = args[1]
	}

	ctx := cmd.Context()

	if err := metadata.ValidateRepositoryName(id); err != nil {
		return err
	}

	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}

	provider, err := hosting.Resolve(ctx, gitRepo, override, signer, client)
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
		repo, err = editMetadata(cmd, gitRepo, repo)
		if err != nil {
			return err
		}
	}

	if err := os.Mkdir(directory, 0777); err != nil {
		return fmt.Errorf("create local directory: %w", err)
	}

	options := gitOptions(cmd)
	options.Stdout = nil
	created, err := walter.Init(ctx, directory, options)
	if err != nil {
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
	if err := created.AddRemote(ctx, "origin", origin); err != nil {
		return fmt.Errorf("hosted repository %s was announced at %s; configure origin in %q: %w", gitURL, origin, directory, err)
	}

	if pushURL := provider.PushURL(id); pushURL != gitURL {
		return created.SetPushInsteadOf(ctx, []string{gitURL}, pushURL)
	}

	return nil
}
