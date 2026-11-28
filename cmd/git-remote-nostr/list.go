// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git-nostr.dev/internal/git"
)

func (t *transport) list(ctx context.Context) error {
	if t.tip != "" {
		_, err := fmt.Fprintf(t.out, "%s HEAD\n\n", t.tip)
		return err
	}
	var failures []error
	for _, endpoint := range t.endpoints {
		refs, err := git.RemoteRefs(ctx, endpoint)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		t.endpoint = endpoint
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
			if _, err := fmt.Fprintf(t.out, "%s %s\n", value, ref.Name); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintln(t.out)
		return err
	}
	if err := errors.Join(failures...); err != nil {
		return fmt.Errorf("no reachable Git endpoint: %w", err)
	}
	return errors.New("announcement has no Git endpoint")
}
