// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"

	"git-nostr.dev/internal/hosting"
	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/publish"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/signing"
	"git-nostr.dev/repository"
)

var forkCmd = &cobra.Command{
	Use:   "fork [repository-id]",
	Short: "Create or attach a personal fork",
	Args:  cobra.MaximumNArgs(1),
	RunE:  withClient(fork),
}

func init() {
	forkCmd.Flags().String("hosting", "", "repository host")
	forkCmd.Flags().BoolP("interactive", "i", false, "edit fork metadata before publishing")
	mainCmd.AddCommand(forkCmd)
}

func fork(cmd *cobra.Command, args []string, gitRepo *walter.Repository, client relay.Client) error {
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

	var id string
	if len(args) > 0 {
		id = args[0]
	}

	ctx := cmd.Context()
	out := cmd.OutOrStdout()

	remotes, err := gitRepo.Remotes(ctx)
	if err != nil {
		return err
	}

	if !slices.Contains(remotes, "origin") {
		return errors.New("git nostr fork requires an origin remote")
	}

	origin, err := gitRepo.RemoteURL(ctx, "origin")
	if err != nil {
		return err
	}

	configured := slices.Contains(remotes, "upstream")
	source := origin
	if configured {
		source, err = gitRepo.RemoteURL(ctx, "upstream")
		if err != nil {
			return err
		}
	}

	name, relationship, err := forkIdentity(ctx, source, id)
	if err != nil {
		return err
	}

	if err := metadata.ValidateRepositoryName(name); err != nil {
		return err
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
		Kind:      nostr.KindRepositoryAnnouncement,
		PublicKey: owner, Identifier: name,
	}
	if relationship[1] == address.AsTagReference() {
		return errors.New("fork would reuse the upstream Nostr repository address")
	}

	repo, found, err := resolve.AnnouncementAtAddress(ctx, address, client)
	if err != nil {
		return fmt.Errorf("check fork announcement address: %w", err)
	}

	creating := !found
	forkURL := resolve.RepositoryURL(address)
	var provider hosting.Provider
	if creating {
		if configured {
			return errors.New("cannot create a fork while upstream is already configured")
		}
		provider, err = hosting.Resolve(ctx, gitRepo, override, signer, client)
		if err != nil {
			return err
		}
		repo, err = provider.Repository(name)
		if err != nil {
			return err
		}
		repo.Tags = append(repo.Tags, relationship)
	} else {
		link := repo.Tags.Find("u")
		if len(link) < 2 || link[1] != relationship[1] {
			return errors.New("an existing announcement at the fork address has a different upstream")
		}
		if configured {
			pointer, err := repository.ResolveURL(ctx, origin)
			if err != nil || pointer.AsTagReference() != address.AsTagReference() {
				return errors.New("cannot attach the existing fork while upstream is already configured")
			}
			client = client.WithRelays(pointer.RelayHints())
			forkURL = origin
		}
	}

	draft := repo
	if interactive {
		draft, err = editMetadata(cmd, gitRepo, repo)
		if err != nil {
			return err
		}
	}

	var branch string
	if creating {
		pushURL := provider.PushURL(name)
		branch, err = seedFork(ctx, gitRepo, provider, name, pushURL, commandOutput(cmd))
		if err != nil {
			return err
		}
		if fetchURL := repo.Clone[0]; fetchURL != pushURL {
			if err := gitRepo.SetPushInsteadOf(ctx, []string{fetchURL}, pushURL); err != nil {
				return fmt.Errorf("seeded hosted fork at %s but could not configure push: %w", fetchURL, err)
			}
		}
	}

	if creating || !reflect.DeepEqual(draft, repo) {
		if err := publish.Announcement(ctx, client.WithRelays(repo.Relays), signer, draft); err != nil {
			if creating {
				return fmt.Errorf("seeded hosted fork at %s but could not publish its announcement: %w", repo.Clone[0], err)
			}
			return fmt.Errorf("update fork announcement: %w", err)
		}
	}

	if !configured {
		if err := configureRemotes(ctx, gitRepo, forkURL); err != nil {
			return err
		}
	}

	if creating {
		fmt.Fprintf(out, "Published %s to %s\n", branch, forkURL)
	} else {
		fmt.Fprintf(out, "Using existing fork %s\n", forkURL)
	}

	return nil
}

func seedFork(ctx context.Context, gitRepo *walter.Repository, provider hosting.Provider, id, gitURL string, options walter.OutputOptions) (string, error) {
	ref, tip, err := gitRepo.FetchDefaultBranch(ctx, "origin", options)
	if err != nil {
		return "", err
	}

	branch := strings.TrimPrefix(ref, "refs/heads/")
	if err := provider.Provision(ctx, id, branch); err != nil {
		return "", err
	}

	if err := gitRepo.PushBranch(ctx, gitURL, tip, ref, options); err != nil {
		return "", fmt.Errorf("created hosted fork at %s but could not seed %s: %w", gitURL, branch, err)
	}

	return branch, nil
}

func configureRemotes(ctx context.Context, gitRepo *walter.Repository, forkURL string) error {
	if err := gitRepo.RenameRemote(ctx, "origin", "upstream"); err != nil {
		return fmt.Errorf("fork announced at %s; rename origin to upstream: %w", forkURL, err)
	}
	if err := gitRepo.AddRemote(ctx, "origin", forkURL); err != nil {
		return fmt.Errorf("fork announced at %s; add origin: %w", forkURL, err)
	}
	if err := gitRepo.ConfigSet(ctx, "remote.pushDefault", "origin"); err != nil {
		return fmt.Errorf("fork announced at %s; set default push remote: %w", forkURL, err)
	}
	return nil
}

func forkIdentity(ctx context.Context, source, id string) (string, nostr.Tag, error) {
	address, err := repository.ResolveURL(ctx, source)
	if err == nil {
		if id == "" {
			id = address.Identifier
		}
		link := nostr.Tag{"u", address.AsTagReference()}
		if len(address.Relays) > 0 {
			link = append(link, address.Relays[0])
		}
		return id, link, nil
	}

	if id == "" {
		return "", nil, errors.New("repository-id is required when the original origin does not resolve to a Nostr repository")
	}
	if err := validateFetchURL(source); err != nil {
		return "", nil, err
	}
	return id, nostr.Tag{"u", source}, nil
}
