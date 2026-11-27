// SPDX-License-Identifier: ISC

package git

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// SaveHTTPSCredential stores a credential through Git's configured helpers and
// verifies that the same credential can be retrieved without prompting.
func SaveHTTPSCredential(ctx context.Context, credentialURL, username, password string) error {
	if credentialURL == "" || username == "" || password == "" || strings.ContainsAny(credentialURL+username+password, "\x00\r\n") {
		return errors.New("invalid HTTPS credential")
	}
	query := "url=" + credentialURL + "\nusername=" + username + "\n"
	approve := exec.CommandContext(ctx, "git", "-c", "credential.useHttpPath=true", "credential", "approve")
	approve.Stdin = strings.NewReader(query + "password=" + password + "\n\n")
	if err := approve.Run(); err != nil {
		return errors.New("Git credential approval failed")
	}

	passwordSaved, err := ReadHTTPSCredential(ctx, credentialURL, username)
	if err != nil || passwordSaved != password {
		return errors.New("Git credential helper did not retain the credential")
	}
	return nil
}

// ReadHTTPSCredential retrieves a password from Git's configured helpers without prompting.
func ReadHTTPSCredential(ctx context.Context, credentialURL, username string) (string, error) {
	if credentialURL == "" || username == "" || strings.ContainsAny(credentialURL+username, "\x00\r\n") {
		return "", errors.New("invalid HTTPS credential")
	}
	fill := exec.CommandContext(ctx, "git", "-c", "credential.useHttpPath=true", "-c", "credential.interactive=false", "credential", "fill")
	fill.Env = append(fill.Environ(), "GIT_TERMINAL_PROMPT=0")
	fill.Stdin = strings.NewReader("url=" + credentialURL + "\nusername=" + username + "\n\n")
	out, err := fill.Output()
	if err == nil {
		for line := range strings.SplitSeq(string(out), "\n") {
			if password, ok := strings.CutPrefix(line, "password="); ok && password != "" {
				return password, nil
			}
		}
	}
	return "", errors.New("Git credential helper did not return a credential")
}
