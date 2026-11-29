// SPDX-License-Identifier: ISC

package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const missingCredential = "git-nostr:credential-missing"

// SaveCredential stores a password through the user's Git helpers and verifies it can be retrieved.
func SaveCredential(ctx context.Context, credentialURL, username, password string) error {
	if password == "" || password == missingCredential || strings.ContainsAny(password, "\x00\r\n") {
		return errors.New("invalid credential password")
	}
	_, err := runCredential(ctx, credentialURL, username, "password="+password+"\n", "credential", "approve")
	if err != nil {
		return err
	}
	saved, err := LookupCredential(ctx, credentialURL, username)
	if err != nil {
		return err
	}
	if saved == nil || *saved != password {
		return errors.New("Git credential helper did not retain the credential")
	}
	return nil
}

// LookupCredential retrieves a password without prompting and returns nil on a miss.
func LookupCredential(ctx context.Context, credentialURL, username string) (*string, error) {
	// Git runs this last helper only when the configured helpers leave the credential incomplete.
	const fallback = "credential.helper=!f() { echo password=" + missingCredential + "; }; f"
	out, err := runCredential(ctx, credentialURL, username, "", "-c", fallback, "credential", "fill")
	if err != nil {
		return nil, err
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		if password, ok := strings.CutPrefix(line, "password="); ok && password != "" {
			if password == missingCredential {
				return nil, nil
			}
			return &password, nil
		}
	}
	return nil, errors.New("Git credential helper returned an incomplete credential")
}

// runCredential invokes Git outside the caller's repository and keeps credential data on stdin.
func runCredential(ctx context.Context, credentialURL, username, passwordField string, args ...string) ([]byte, error) {
	if credentialURL == "" || username == "" || strings.ContainsAny(credentialURL+username, "\x00\r\n") {
		return nil, errors.New("invalid credential address")
	}
	dir, err := os.MkdirTemp("", "git-nostr-credential-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	options := []string{"-c", "credential.useHttpPath=true", "-c", "credential.interactive=false"}
	cmd := exec.CommandContext(ctx, "git", append(options, args...)...)
	cmd.Dir = dir
	for _, entry := range cmd.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(name) {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir), "GIT_TERMINAL_PROMPT=0")
	cmd.Stdin = strings.NewReader("url=" + credentialURL + "\nusername=" + username + "\n" + passwordField + "\n")
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("Git credential " + args[len(args)-1] + " failed")
	}
	return out, nil
}
