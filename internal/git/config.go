// SPDX-License-Identifier: ISC

package git

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
)

// ConfigGet returns the last value, or an empty string when the key is absent.
func ConfigGet(ctx context.Context, key string) (string, error) {
	out, err := config(ctx, "--get", key)
	return string(out), err
}

// ConfigGetAll returns all matching values in Git's order.
func ConfigGetAll(ctx context.Context, key string) ([]string, error) {
	out, err := config(ctx, "--get-all", key)
	if err != nil || out == nil {
		return nil, err
	}
	return strings.Split(string(out), "\x00"), nil
}

// ConfigSet writes a value to the repository-local configuration.
func ConfigSet(ctx context.Context, key, value string) error {
	_, err := run(ctx, "", "config", "--local", "--", key, value)
	return err
}

// ConfigAdd appends a value to the repository-local configuration.
func ConfigAdd(ctx context.Context, key, value string) error {
	_, err := run(ctx, "", "config", "--local", "--add", "--", key, value)
	return err
}

// ConfigReplaceAll replaces all repository-local values for key with one value.
func ConfigReplaceAll(ctx context.Context, key, value string) error {
	_, err := run(ctx, "", "config", "--local", "--replace-all", "--", key, value)
	return err
}

// ConfigUnsetAll removes every repository-local value for key, if present.
func ConfigUnsetAll(ctx context.Context, key string) error {
	_, err := configOutput(ctx, 5, "--local", "--unset-all", "--", key)
	return err
}

// SetPushInsteadOf sets a local push destination for each fetch URL. It
// replaces exact local mappings and leaves mappings for other URLs alone.
func SetPushInsteadOf(ctx context.Context, fetch []string, push string) error {
	out, err := config(ctx, "--get-regexp", `^url\..*\.pushinsteadof$`, "--local")
	if err != nil {
		return err
	}
	key := "url." + push + ".pushinsteadof"
	for entry := range strings.SplitSeq(string(out), "\x00") {
		name, value, ok := strings.Cut(entry, "\n")
		if !ok || name == key || !slices.Contains(fetch, value) {
			continue
		}
		if _, err := configOutput(ctx, 5, "--local", "--fixed-value", "--unset-all", "--", name, value); err != nil {
			return err
		}
	}
	for _, from := range fetch {
		if err := setPushInsteadOf(ctx, key, from, push); err != nil {
			return err
		}
	}
	return nil
}

func setPushInsteadOf(ctx context.Context, key, fetch, push string) error {
	current, err := resolveOriginPushURL(ctx, fetch)
	if err != nil || current == push {
		return err
	}
	if err := ConfigAdd(ctx, key, fetch); err != nil {
		return err
	}
	current, err = resolveOriginPushURL(ctx, fetch)
	if err != nil {
		return err
	}
	if current != push {
		return errors.New("an existing Git URL rewrite takes precedence over the requested push URL")
	}
	return nil
}

func resolveOriginPushURL(ctx context.Context, endpoint string) (string, error) {
	out, err := run(ctx, "", "-c", "remote.origin.url=", "-c", "remote.origin.pushurl=",
		"-c", "remote.origin.url="+endpoint, "remote", "get-url", "--push", "--", "origin")
	return trimLine(out), err
}

// AssociatePullRequest appends an original PR pointer to the branch's shared local configuration.
func AssociatePullRequest(ctx context.Context, branch, pointer string) error {
	return ConfigAdd(ctx, "branch."+branch+".nostr-pr", pointer)
}

// PullRequestAssociations reads the PR pointers stored locally for a branch.
func PullRequestAssociations(ctx context.Context, branch string) ([]string, error) {
	out, err := config(ctx, "--get-all", "branch."+branch+".nostr-pr", "--local")
	if err != nil || out == nil {
		return nil, err
	}
	return strings.Split(string(out), "\x00"), nil
}

func config(ctx context.Context, option, key string, scope ...string) ([]byte, error) {
	args := append(scope, "--null", option, "--", key)
	out, err := configOutput(ctx, 1, args...)
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(out, []byte{0}), nil
}

func configOutput(ctx context.Context, absentExitCode int, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"config"}, args...)...)
	var diagnostics bytes.Buffer
	cmd.Stderr = io.MultiWriter(os.Stderr, &diagnostics)
	out, err := cmd.Output()
	if status, ok := errors.AsType[*exec.ExitError](err); ok && status.ExitCode() == absentExitCode && diagnostics.Len() == 0 {
		return nil, nil
	}
	return out, err
}
