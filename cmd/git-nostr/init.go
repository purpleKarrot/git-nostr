// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
)

var initCmd = &cobra.Command{
	Use:   "init <repository-id>",
	Short: "Announce an existing repository",
	Args:  cobra.ExactArgs(1),
	RunE:  withClient(initRepository),
}

func init() {
	initCmd.Flags().BoolP("interactive", "i", false, "edit repository metadata before publishing")
	initCmd.Flags().String("from", "", "inherit metadata from an existing Nostr repository")
	mainCmd.AddCommand(initCmd)
}

func initRepository(cmd *cobra.Command, args []string, client relay.Client) error {
	if len(client.URLs()) == 0 {
		return errors.New("configure at least one relay with nostr.relay")
	}

	ctx := cmd.Context()
	interactive, err := cmd.Flags().GetBool("interactive")
	if err != nil {
		return err
	}

	from, err := cmd.Flags().GetString("from")
	if err != nil {
		return err
	}

	id := args[0]
	if err := metadata.ValidateRepositoryName(id); err != nil {
		return err
	}

	fetch, err := git.RemoteURLs(ctx, "origin", false)
	if err != nil {
		return fmt.Errorf("read origin fetch URLs: %w", err)
	}

	clone, err := cloneURLs(fetch)
	if err != nil {
		return err
	}

	push, err := git.RemoteURLs(ctx, "origin", true)
	if err != nil {
		return fmt.Errorf("read origin push URLs: %w", err)
	}

	pushURLs, err := git.ConfigGetAll(ctx, "remote.origin.pushurl")
	if err != nil {
		return err
	}
	preservePush := len(pushURLs) != 0 || push[0] != fetch[0]
	if preservePush && git.IsNostrURL(push[0]) {
		return errors.New("origin's push URL cannot invoke the Nostr remote helper")
	}

	signer, err := signing.Load(ctx)
	if err != nil {
		return err
	}

	owner, err := signer.GetPublicKey(ctx)
	if err != nil {
		return err
	}

	address := nostr.EntityPointer{
		Kind:       nostr.KindRepositoryAnnouncement,
		PublicKey:  owner,
		Identifier: id,
	}
	if _, found, err := resolve.AnnouncementAtAddress(ctx, address, client); err != nil {
		return fmt.Errorf("check repository announcement: %w", err)
	} else if found {
		return fmt.Errorf("a repository is already announced at %s", resolve.RepositoryURL(address))
	}

	repo := nip34.Repository{
		ID:     id,
		Name:   id,
		Clone:  clone,
		Relays: client.URLs(),
	}
	if from != "" {
		source, err := resolve.Announcement(ctx, from, client)
		if err != nil {
			return fmt.Errorf("resolve source announcement: %w", err)
		}
		repo = inheritMetadata(repo, source)
	}
	if interactive {
		repo, err = metadata.Edit(ctx, repo)
		if err != nil {
			return err
		}
	}

	if err := publish.Announcement(ctx, client, signer, repo); err != nil {
		return fmt.Errorf("publish repository announcement: %w", err)
	}

	origin := resolve.RepositoryURL(address)
	if err := switchOrigin(ctx, origin, repo.Clone, push[0], preservePush); err != nil {
		return fmt.Errorf("repository announced at %s; update origin: %w", origin, err)
	}
	return nil
}

func inheritMetadata(repo, source nip34.Repository) nip34.Repository {
	repo.Name = source.Name
	repo.Description = source.Description
	repo.Web = slices.Clone(source.Web)
	for tag := range source.Tags.FindAll("t") {
		repo.Tags = append(repo.Tags, slices.Clone(tag))
	}
	return repo
}

func cloneURLs(fetch []string) ([]string, error) {
	var clone []string
	for _, endpoint := range fetch {
		if err := validateFetchURL(endpoint); err != nil {
			return nil, err
		}
		if !slices.Contains(clone, endpoint) {
			clone = append(clone, endpoint)
		}
	}
	return clone, nil
}

func validateFetchURL(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(endpoint, "?#") {
		return errors.New("fetch URL must use HTTPS without credentials, a query string, or a fragment")
	}
	return nil
}

func switchOrigin(ctx context.Context, origin string, fetch []string, push string, preservePush bool) error {
	if preservePush {
		if err := git.SetPushInsteadOf(ctx, fetch, push); err != nil {
			return err
		}
		if err := git.ConfigUnsetAll(ctx, "remote.origin.pushurl"); err != nil {
			return err
		}
	}
	return git.ConfigReplaceAll(ctx, "remote.origin.url", origin)
}
