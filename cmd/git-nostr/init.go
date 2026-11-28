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
	Use:   "init (<repository-id> | --push-url <url>)",
	Short: "Announce an existing repository or configure local pushes",
	Args: func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed("push-url") {
			return cobra.ExactArgs(1)(cmd, args)
		}
		pushURL, err := cmd.Flags().GetString("push-url")
		if err != nil {
			return err
		}
		interactive, err := cmd.Flags().GetBool("interactive")
		if err != nil {
			return err
		}
		if pushURL == "" || interactive {
			return errors.New("--push-url requires a URL and cannot be combined with --interactive")
		}
		return cobra.NoArgs(cmd, args)
	},
	RunE: withClient(initRepository),
}

func init() {
	initCmd.Flags().BoolP("interactive", "i", false, "edit repository metadata before publishing")
	initCmd.Flags().String("push-url", "", "configure the local push URL for a Nostr origin")
	mainCmd.AddCommand(initCmd)
}

func initRepository(cmd *cobra.Command, args []string, client relay.Client) error {
	pushURL, err := cmd.Flags().GetString("push-url")
	if err != nil {
		return err
	}

	ctx := cmd.Context()

	if pushURL != "" {
		return configurePush(ctx, client, pushURL)
	}

	interactive, err := cmd.Flags().GetBool("interactive")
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
	if _, err := resolve.AnnouncementAtAddress(ctx, address, client); err == nil {
		return fmt.Errorf("a repository is already announced at %s", resolve.RepositoryURL(address))
	} else if !errors.Is(err, resolve.ErrAnnouncementNotFound) {
		return fmt.Errorf("check repository announcement: %w", err)
	}

	repo := nip34.Repository{
		ID:     id,
		Name:   id,
		Clone:  clone,
		Relays: client.URLs(),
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

func configurePush(ctx context.Context, client relay.Client, push string) error {
	if git.IsNostrURL(push) {
		return errors.New("push URL cannot invoke the Nostr remote helper")
	}
	origin, err := git.RemoteURL(ctx, "", "origin")
	if err != nil {
		return fmt.Errorf("read origin: %w", err)
	}
	address, err := resolve.RepositoryAddress(ctx, origin)
	if err != nil {
		return fmt.Errorf("resolve origin: %w", err)
	}
	repo, err := resolve.AnnouncementAtAddress(ctx, address, client)
	if err != nil {
		return err
	}
	if len(repo.Clone) == 0 {
		return errors.New("repository has no clone URLs")
	}
	if err := git.SetPushInsteadOf(ctx, repo.Clone, push); err != nil {
		return err
	}
	return git.ConfigUnsetAll(ctx, "remote.origin.pushurl")
}
