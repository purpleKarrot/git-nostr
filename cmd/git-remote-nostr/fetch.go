// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git-nostr.dev/internal/git"
)

func (t *transport) fetch(ctx context.Context, batch []string) error {
	if t.endpoint == "" && t.tip == "" {
		return errors.New("fetch requested before endpoint selection")
	}
	ids := make([]string, 0, len(batch))
	for _, request := range batch {
		id, _, ok := strings.Cut(request, " ")
		if !ok || !git.IsObjectID(id) || (t.tip != "" && id != t.tip) {
			return errors.New("invalid object ID in fetch request")
		}
		ids = append(ids, id)
	}
	if t.tip != "" {
		if err := git.FetchPullRequestTip(ctx, t.tip, t.endpoints); err != nil {
			return err
		}
	} else if err := git.FetchNetworkObjects(ctx, t.endpoint, ids); err != nil {
		return fmt.Errorf("fetch from %s: %w", t.endpoint, err)
	}
	_, err := fmt.Fprintln(t.out)
	return err
}
