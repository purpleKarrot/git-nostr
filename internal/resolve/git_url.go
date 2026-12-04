// SPDX-License-Identifier: ISC

package resolve

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/repository"

	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip19"
)

// GitSource describes the Git endpoints and identity resolved from a Nostr URL.
type GitSource struct {
	// Clone lists the advertised Git endpoints in preferred order.
	Clone []string

	// Upstream is the original repository URL for a fork, when available.
	Upstream string

	// Commit pins a PR or revision to an exact Git object ID when set.
	Commit string

	// Address identifies the repository for a repository URL. It is unset for event URLs.
	Address nostr.EntityPointer

	// Relays lists the announcement's relays for a repository URL.
	Relays []string

	// ReadOnly marks event URLs that support fetching only.
	ReadOnly bool
}

// IsEventURL reports whether raw has the fetch-only Git event URL form.
func IsEventURL(raw string) bool {
	value, ok := strings.CutPrefix(raw, repository.URLPrefix)
	return ok && strings.HasPrefix(strings.ToLower(value), "nevent1") && !strings.Contains(value, "/")
}

// GitURL resolves a nostr:// repository URL or nostr://<nevent> to Git
// endpoints. Repository URLs use the newest verified announcement for the
// address. Event URLs are fetch-only. An announcement or PR revision event
// pins the result to that event, while an original PR event follows its
// latest eligible revision.
//
// Each lookup uses usable hints from the reference being resolved and the
// client's relays.
func GitURL(ctx context.Context, raw string, client relay.Client) (GitSource, error) {
	if IsEventURL(raw) {
		return eventGitSource(ctx, strings.TrimPrefix(raw, repository.URLPrefix), client)
	}
	address, err := repository.ResolveURL(ctx, raw)
	if err != nil {
		return GitSource{}, err
	}
	repo, found, err := AnnouncementAtAddress(ctx, address, client)
	if err != nil {
		return GitSource{}, err
	}
	if !found {
		return GitSource{}, fmt.Errorf("repository announcement for %s not found", raw)
	}
	return GitSource{
		Clone:    repo.Clone,
		Upstream: upstreamURL(repo.Event.Tags.Find("u")),
		Address:  address,
		Relays:   repo.Relays,
	}, nil
}

func eventGitSource(ctx context.Context, nevent string, client relay.Client) (GitSource, error) {
	event, reader, err := eventFromNevent(ctx, nevent, client)
	if err != nil {
		return GitSource{}, err
	}
	switch event.Kind {
	case nostr.KindRepositoryAnnouncement:
		repo, err := parseAnnouncement(event)
		if err != nil {
			return GitSource{}, err
		}
		return GitSource{
			Clone:    repo.Clone,
			Upstream: upstreamURL(event.Tags.Find("u")),
			ReadOnly: true}, nil
	case nostr.KindGitPullRequest, nostr.KindGitPullRequestUpdate:
		tip, err := pullRequestTip(ctx, event, reader)
		if err != nil {
			return GitSource{}, err
		}
		return GitSource{
			Clone:    tip.Revision.CloneURLs,
			Commit:   tip.Revision.Commit,
			ReadOnly: true,
		}, nil
	default:
		return GitSource{}, fmt.Errorf("event kind %d is not a Git source", event.Kind)
	}
}

func upstreamURL(tag nostr.Tag) string {
	if len(tag) < 2 {
		return ""
	}
	if strings.HasPrefix(tag[1], "30617:") {
		address, err := parseRepositoryAddress(tag[1])
		if err != nil || len(address.Identifier) > 255 {
			return ""
		}
		if len(tag) > 2 && relay.ValidURL(tag[2]) {
			address.Relays = append(address.Relays, tag[2])
		}
		return repository.URLPrefix + nip19.EncodePointer(address)
	}
	return tag[1]
}

func parseEvent(input string) (nostr.EventPointer, error) {
	prefix, value, err := nip19.Decode(input)
	if err != nil || prefix != "nevent" {
		return nostr.EventPointer{}, errors.New("invalid nevent")
	}
	return value.(nostr.EventPointer), nil
}

func eventFromNevent(ctx context.Context, nevent string, client relay.Client) (nostr.Event, relay.Client, error) {
	pointer, err := parseEvent(nevent)
	if err != nil {
		return nostr.Event{}, nil, err
	}
	reader := client.WithRelays(pointer.Relays)
	event, err := reader.FetchEvent(ctx, pointer.ID)
	return event, reader, err
}
