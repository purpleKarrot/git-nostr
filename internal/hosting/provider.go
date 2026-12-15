// SPDX-License-Identifier: ISC

package hosting

import (
	"context"
	"errors"
	"fmt"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"

	"git-nostr.dev/internal/relay"
)

// Provider prepares repository announcements and provisions hosted Git repositories.
type Provider struct {
	backend backend
	client  relay.Client
}

type backend interface {
	cloneURL(id string) (string, error)
	pushURL(id string) string
	provision(ctx context.Context, id, initialBranch string) error
}

// Repository returns announcement defaults without contacting the host.
// Its first clone URL identifies the repository created by Provision.
// The caller must supply a validated repository name.
func (p Provider) Repository(id string) (nip34.Repository, error) {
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

// PushURL returns the Git push endpoint for a validated repository name.
func (p Provider) PushURL(id string) string {
	return p.backend.pushURL(id)
}

// Provision creates a bare repository.
// An empty initialBranch lets the host choose the default.
// The caller must supply a validated repository name.
func (p Provider) Provision(ctx context.Context, id, initialBranch string) error {
	return p.backend.provision(ctx, id, initialBranch)
}

// Resolve selects the host from the override or the nostr.hosting Git setting.
func Resolve(ctx context.Context, repo *walter.Repository, override string, _ nostr.Signer, client relay.Client) (Provider, error) {
	host := override
	if host == "" {
		var err error
		host, err = repo.ConfigGet(ctx, "nostr.hosting")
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
