// SPDX-License-Identifier: ISC

package hosting

import (
	"context"
	"errors"
	"fmt"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/relay"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
)

// Provider prepares repository announcements and provisions hosted Git repositories.
type Provider struct {
	backend backend
	client  relay.Client
}

type backend interface {
	cloneURL(id string) (string, error)
	provision(ctx context.Context, id, initialBranch string) error
}

// Repository returns announcement defaults without contacting the host.
// Its first clone URL identifies the repository created by Provision.
func (p Provider) Repository(id string) (nip34.Repository, error) {
	if err := metadata.ValidateRepositoryName(id); err != nil {
		return nip34.Repository{}, err
	}
	cloneURL, err := p.backend.cloneURL(id)
	if err != nil {
		return nip34.Repository{}, err
	}
	return nip34.Repository{
		ID:     id,
		Name:   id,
		Clone:  []string{cloneURL},
		Relays: p.client.URLs(),
	}, nil
}

// Provision creates a bare repository.
// An empty initialBranch lets the host choose the default.
func (p Provider) Provision(ctx context.Context, id, initialBranch string) error {
	if err := metadata.ValidateRepositoryName(id); err != nil {
		return err
	}
	return p.backend.provision(ctx, id, initialBranch)
}

// Resolve selects the host from the override or the nostr.hosting Git setting.
func Resolve(ctx context.Context, override string, _ nostr.Signer, client relay.Client) (Provider, error) {
	host := override
	if host == "" {
		var err error
		host, err = git.ConfigGet(ctx, "nostr.hosting")
		if err != nil {
			return Provider{}, fmt.Errorf("read Git setting nostr.hosting: %w", err)
		}
	}
	switch host {
	case "github":
		github, err := resolveGitHub(ctx)
		if err != nil {
			return Provider{}, err
		}
		return Provider{backend: github, client: client}, nil
	case "":
		return Provider{}, errors.New("set nostr.hosting or pass --hosting")
	default:
		return Provider{}, fmt.Errorf("unsupported hosting %q", host)
	}
}
