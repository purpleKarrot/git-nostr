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
	ids, err := fetchObjectIDs(requests, t.tip)
	if err != nil {
		return err
	}
	if t.endpoint == "" && t.tip == "" {
		return errors.New("fetch requested before endpoint selection")
	}
	if t.cloning && t.upstream != "" {
		if err := git.AddRemote(ctx, "", "upstream", t.upstream); err != nil {
			return fmt.Errorf("restore upstream remote: %w", err)
		}
		t.upstream = ""
	}
	if t.tip != "" {
		if err := git.FetchPullRequestTip(ctx, t.tip, t.endpoints); err != nil {
			return err
		}
	} else if err := git.FetchNetworkObjects(ctx, t.endpoint, ids); err != nil {
		return fmt.Errorf("fetch from %s: %w", t.endpoint, err)
	}
	_, err = fmt.Fprintln(t.out)
	return err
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
