// SPDX-License-Identifier: ISC

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"git-nostr.dev/internal/git"
)

func (t *transport) option(ctx context.Context, value string) error {
	name, setting, _ := strings.Cut(value, " ")
	response := "unsupported"
	if name == "cas" {
		ref, id, ok := strings.Cut(setting, ":")
		if !ok || !strings.HasPrefix(ref, "refs/") || !git.IsObjectID(id) {
			return errors.New("invalid force-with-lease request")
		}
		if t.leases == nil {
			t.leases = make(map[string]string)
		}
		t.leases[ref], response = id, "ok"
	} else if setting == "true" || setting == "false" {
		switch name {
		case "cloning":
			if setting == "true" && t.upstream != "" {
				if err := git.AddRemote(ctx, "", "upstream", t.upstream); err != nil {
					return fmt.Errorf("restore upstream remote: %w", err)
				}
				t.upstream = ""
			}
			response = "ok"
		case "dry-run":
			t.dryRun, response = setting == "true", "ok"
		case "atomic":
			t.atomic, response = setting == "true", "ok"
		}
	}
	_, err := fmt.Fprintln(t.out, response)
	return err
}
