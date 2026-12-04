// SPDX-License-Identifier: ISC

package main

import (
	"fmt"
	"strconv"
	"strings"
)

func (t *transport) option(args string) error {
	name, setting, _ := strings.Cut(args, " ")
	switch name {
	case "cas":
		if decoded, err := strconv.Unquote(setting); err == nil {
			setting = decoded
		}
		ref, id, _ := strings.Cut(setting, ":")
		t.leases[ref] = id
	case "cloning":
		t.cloning = setting == "true"
	case "dry-run":
		t.dryRun = setting == "true"
	case "atomic":
		t.atomic = setting == "true"
	default:
		_, err := fmt.Fprintln(t.out, "unsupported")
		return err
	}
	_, err := fmt.Fprintln(t.out, "ok")
	return err
}
