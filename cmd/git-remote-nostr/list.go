// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"chorse.dev/walter"

	"git-nostr.dev/internal/resolve"
)

func (t *transport) list(ctx context.Context) error {
	if t.batchCommand != "" {
		panic("list requested during a batch")
	}
	if t.source == nil {
		source, err := resolve.GitURL(ctx, t.url, t.client)
		if err != nil {
			return err
		}
		t.source = &source
	}
	if t.source.Commit != "" {
		_, err := fmt.Fprintf(t.out, "%s HEAD\n\n", t.source.Commit)
		return err
	}
	endpoint, refs, err := discoverRemoteRefs(ctx, t.repo, t.source.Clone)
	if err != nil {
		return err
	}
	t.endpoint = endpoint
	return writeRemoteRefs(t.out, refs)
}

func discoverRemoteRefs(ctx context.Context, repo *walter.Repository, endpoints []string) (string, []walter.RemoteRef, error) {
	var failures []error
	for _, endpoint := range endpoints {
		refs, err := repo.RemoteRefs(ctx, endpoint)
		if err == nil {
			return endpoint, refs, nil
		}
		failures = append(failures, err)
	}
	if err := errors.Join(failures...); err != nil {
		return "", nil, fmt.Errorf("no reachable Git endpoint: %w", err)
	}
	return "", nil, errors.New("announcement has no Git endpoint")
}

func writeRemoteRefs(out io.Writer, refs []walter.RemoteRef) error {
	symbolicRefs := make(map[string]bool)
	for _, ref := range refs {
		if symbolicRefs[ref.Name] || strings.HasSuffix(ref.Name, "^{}") {
			continue
		}
		value := ref.ID
		if ref.Target != "" {
			value = "@" + ref.Target
			symbolicRefs[ref.Name] = true
		}
		if _, err := fmt.Fprintf(out, "%s %s\n", value, ref.Name); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(out)
	return err
}
