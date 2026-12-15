// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"chorse.dev/walter"
)

func fetchObjects(ctx context.Context, t *transport, requests []string) error {
	if t.source == nil {
		panic("fetch requested before endpoint selection")
	}
	tip := t.source.Commit
	ids := fetchObjectIDs(requests, tip)
	if t.endpoint == "" && tip == "" {
		panic("fetch requested before endpoint selection")
	}
	if t.cloning && t.source.Upstream != "" {
		if err := restoreUpstream(ctx, t.repo, t.source.Upstream); err != nil {
			return fmt.Errorf("restore upstream remote: %w", err)
		}
	}
	if tip != "" {
		if err := t.repo.FetchCommit(ctx, tip, t.source.Clone, t.output); err != nil {
			return err
		}
	} else if err := t.repo.FetchObjects(ctx, t.endpoint, ids, t.output); err != nil {
		return fmt.Errorf("fetch from %s: %w", t.endpoint, err)
	}
	_, err := fmt.Fprintln(t.out)
	return err
}

func restoreUpstream(ctx context.Context, repo *walter.Repository, upstream string) error {
	urls, err := repo.ConfigGetAll(ctx, "remote.upstream.url")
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
	return repo.AddRemote(ctx, "upstream", upstream)
}

func fetchObjectIDs(requests []string, tip string) []string {
	ids := make([]string, 0, len(requests))
	for _, args := range requests {
		id, _, _ := strings.Cut(args, " ")
		if tip != "" && id != tip {
			panic("fetch requested an object other than the advertised tip")
		}
		ids = append(ids, id)
	}
	return ids
}
