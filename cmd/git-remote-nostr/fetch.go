// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git-nostr.dev/internal/git"
)

func fetchObjects(ctx context.Context, t *transport, requests []string) error {
	if t.source == nil {
		return errors.New("fetch requested before endpoint selection")
	}
	tip := t.source.Commit
	ids, err := fetchObjectIDs(requests, tip)
	if err != nil {
		return err
	}
	if t.endpoint == "" && tip == "" {
		return errors.New("fetch requested before endpoint selection")
	}
	if t.cloning && t.source.Upstream != "" {
		if err := restoreUpstream(ctx, t.source.Upstream); err != nil {
			return fmt.Errorf("restore upstream remote: %w", err)
		}
	}
	if tip != "" {
		if err := git.FetchPullRequestTip(ctx, tip, t.source.Clone, t.output); err != nil {
			return err
		}
	} else if err := git.FetchNetworkObjects(ctx, t.endpoint, ids, t.output); err != nil {
		return fmt.Errorf("fetch from %s: %w", t.endpoint, err)
	}
	_, err = fmt.Fprintln(t.out)
	return err
}

func restoreUpstream(ctx context.Context, upstream string) error {
	urls, err := git.ConfigGetAll(ctx, "remote.upstream.url")
	if err != nil {
		return err
	}
	for _, url := range urls {
		if url != upstream {
			return errors.New("upstream remote already exists with a different URL")
		}
	}
	if len(urls) != 0 {
		return nil
	}
	return git.AddRemote(ctx, "", "upstream", upstream)
}

func fetchObjectIDs(requests []string, tip string) ([]string, error) {
	ids := make([]string, 0, len(requests))
	for _, args := range requests {
		id, ref, ok := strings.Cut(args, " ")
		if !ok || !git.IsObjectID(id) ||
			ref == "" || strings.ContainsAny(ref, " \t") {
			return nil, errors.New("invalid fetch request")
		}
		if tip != "" && id != tip {
			return nil, errors.New("invalid object ID in fetch request")
		}
		ids = append(ids, id)
	}
	return ids, nil
}
