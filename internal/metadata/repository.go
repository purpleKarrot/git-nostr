// SPDX-License-Identifier: ISC

package metadata

import (
	"errors"
	"fmt"
	"strings"
)

// ValidateRepositoryName checks that a name fits a Nostr address and one path component.
func ValidateRepositoryName(name string) error {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00\r\n") {
		return fmt.Errorf("invalid repository name %q", name)
	}
	// NIP-19 stores the repository identifier length in one byte.
	if len(name) > 255 {
		return errors.New("repository name is too long for a Nostr address")
	}
	return nil
}
