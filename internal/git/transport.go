// SPDX-License-Identifier: ISC

package git

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"

	"golang.org/x/term"
)

// OutputOptions selects the output of Git transfers.
type OutputOptions struct {
	Verbosity int
	Progress  bool
}

func DefaultOutputOptions() OutputOptions {
	return OutputOptions{
		Verbosity: 1,
		Progress:  term.IsTerminal(int(os.Stderr.Fd())),
	}
}

// FetchDefaultBranch fetches the advertised default tip without updating local refs.
func FetchDefaultBranch(ctx context.Context, remote string, preferences OutputOptions) (string, string, error) {
	out, err := run(ctx, "", "ls-remote", "--symref", "--", remote, "HEAD")
	if err != nil {
		return "", "", fmt.Errorf("read upstream default branch: %w", err)
	}
	var ref, tip string
	for _, advertised := range parseRemoteRefs(out) {
		if advertised.Name == "HEAD" {
			if strings.HasPrefix(advertised.Target, "refs/heads/") {
				ref = advertised.Target
			} else if advertised.ID != "" {
				tip = advertised.ID
			}
		}
	}
	if ref == "" || tip == "" {
		return "", "", fmt.Errorf("%s has no advertised default branch with a commit", remote)
	}
	cmd := exec.CommandContext(ctx, "git", objectFetchArgs(remote, []string{tip}, preferences)...)
	if _, err := gitOutput(cmd); err != nil {
		return "", "", fmt.Errorf("fetch upstream default tip: %w", err)
	}
	return ref, tip, nil
}

// PushBranch pushes one object to a branch using the configured Git transport.
func PushBranch(ctx context.Context, endpoint, tip, ref string, preferences OutputOptions) error {
	args := []string{"push", "--no-follow-tags", "--recurse-submodules=no"}
	args = append(args, transferOutputArgs(preferences, false)...)
	args = append(args, "--", endpoint, tip+":"+ref)
	cmd := exec.CommandContext(ctx, "git", args...)
	_, err := gitOutput(cmd)
	return err
}

// RemoteRef is an advertised object ID or symbolic target for a Git ref.
type RemoteRef struct {
	// Name is the advertised ref name, such as HEAD or refs/heads/main.
	Name string

	// ID is the advertised object ID, or empty on a symbolic-ref record.
	ID string

	// Target is the full ref named by a symbolic ref, or empty on an object-ID record.
	Target string
}

// RemoteRefs reads advertised refs at a URL supplied by a Nostr event.
func RemoteRefs(ctx context.Context, endpoint string) ([]RemoteRef, error) {
	out, err := gitOutput(transportCommand(ctx, "ls-remote", "--symref", "--", endpoint))
	if err != nil {
		return nil, err
	}
	return parseRemoteRefs(out), nil
}

// AdvertisesCommit reports whether an event-selected endpoint advertises the exact commit.
func AdvertisesCommit(ctx context.Context, endpoint, commit string) (bool, error) {
	refs, err := RemoteRefs(ctx, endpoint)
	if err != nil {
		return false, err
	}
	for _, ref := range refs {
		if ref.ID == commit && ref.ID != "" {
			return true, nil
		}
	}
	return false, nil
}

// FetchNetworkObjects fetches objects from an event URL without updating local refs.
func FetchNetworkObjects(ctx context.Context, endpoint string, ids []string, preferences OutputOptions) error {
	_, err := gitOutput(transportCommand(ctx, objectFetchArgs(endpoint, ids, preferences)...))
	return err
}

// FetchPullRequestTip tries the signed PR's clone URLs in order for the selected commit.
func FetchPullRequestTip(ctx context.Context, commit string, endpoints []string, preferences OutputOptions) error {
	var failures []error
	for _, endpoint := range endpoints {
		if err := FetchNetworkObjects(ctx, endpoint, []string{commit}, preferences); err != nil {
			failures = append(failures, err)
			continue
		}
		return nil
	}
	if len(failures) == 0 {
		return errors.New("PR has no Git endpoint")
	}
	return fmt.Errorf("fetch PR tip %s: %w", commit, errors.Join(failures...))
}

// IsNostrURL reports whether a URL explicitly selects the Nostr remote helper.
func IsNostrURL(endpoint string) bool {
	return strings.HasPrefix(endpoint, "nostr://") || strings.HasPrefix(endpoint, "nostr::")
}

// PushOptions controls a network push.
type PushOptions struct {
	Output OutputOptions

	// DryRun checks the push without updating remote refs.
	DryRun bool

	// Atomic requires the remote to apply all ref updates together.
	Atomic bool

	// Leases specifies the expected old tips using ref:objectID syntax.
	Leases []string
}

// PushNetworkRefs pushes explicit refspecs and returns Git's porcelain statuses.
func PushNetworkRefs(ctx context.Context, endpoint string, refspecs []string, options PushOptions) ([]byte, error) {
	args := []string{"push", "--porcelain", "--no-verify", "--no-follow-tags", "--recurse-submodules=no"}
	if options.DryRun {
		args = append(args, "--dry-run")
	}
	if options.Atomic {
		args = append(args, "--atomic")
	}
	for _, lease := range options.Leases {
		args = append(args, "--force-with-lease="+lease)
	}
	args = append(args, transferOutputArgs(options.Output, true)...)
	args = append(args, "--", endpoint)
	return gitOutput(transportCommand(ctx, append(args, refspecs...)...))
}

// IsObjectID checks a full Git SHA-1 or SHA-256 object ID.
func IsObjectID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func parseRemoteRefs(out []byte) []RemoteRef {
	var refs []RemoteRef
	for line := range strings.SplitSeq(string(out), "\n") {
		value, name, ok := strings.Cut(line, "\t")
		if !ok {
			continue
		}
		if target, symbolic := strings.CutPrefix(value, "ref: "); symbolic && target != "" {
			refs = append(refs, RemoteRef{Name: name, Target: target})
		} else if IsObjectID(value) {
			refs = append(refs, RemoteRef{Name: name, ID: value})
		}
	}
	return refs
}

func objectFetchArgs(endpoint string, ids []string, preferences OutputOptions) []string {
	args := []string{"fetch", "--no-tags", "--no-write-fetch-head", "--no-auto-maintenance",
		"--no-recurse-submodules", "--refmap="}
	args = append(args, transferOutputArgs(preferences, false)...)
	args = append(args, "--", endpoint)
	return append(args, ids...)
}

// A porcelain push must report every requested ref, even in quiet mode.
func transferOutputArgs(preferences OutputOptions, porcelain bool) []string {
	var args []string
	if preferences.Verbosity == 0 && !porcelain {
		args = append(args, "--quiet")
	}
	for i := 1; i < preferences.Verbosity; i++ {
		args = append(args, "--verbose")
	}
	if preferences.Progress {
		args = append(args, "--progress")
	} else {
		args = append(args, "--no-progress")
	}
	return args
}

func transportCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "protocol.nostr.allow=never"}, args...)...)
	cmd.Env = append(cmd.Environ(), "GIT_PROTOCOL_FROM_USER=0")
	// GIT_ALLOW_PROTOCOL takes precedence over protocol.nostr.allow.
	if allowed, ok := os.LookupEnv("GIT_ALLOW_PROTOCOL"); ok {
		protocols := slices.DeleteFunc(strings.Split(allowed, ":"), func(protocol string) bool {
			return protocol == "nostr"
		})
		cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL="+strings.Join(protocols, ":"))
	}
	return cmd
}
