// SPDX-License-Identifier: ISC

package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FormatPatches returns the selected mail patches in Git's order.
func FormatPatches(ctx context.Context, selection string) ([]string, error) {
	arg, err := patchSelection(ctx, selection)
	if err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "git-nostr.dev-patches-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out, err := run(ctx, "", "format-patch", "--no-cover-letter", "--no-thread", "--binary",
		"--numbered-files", "--output-directory", dir, arg, "--")
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("the selection contains no patches")
	}
	var patches []string
	for path := range bytes.SplitSeq(bytes.TrimSuffix(out, []byte{'\n'}), []byte{'\n'}) {
		content, err := os.ReadFile(string(path))
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(content) {
			return nil, fmt.Errorf("patch %d contains invalid UTF-8", len(patches)+1)
		}
		patches = append(patches, string(content))
	}
	return patches, nil
}

// IsPatchCount reports whether the argument is a Git-style -N patch count.
func IsPatchCount(arg string) bool {
	number, ok := strings.CutPrefix(arg, "-")
	_, err := strconv.ParseUint(number, 10, 32)
	return ok && err == nil
}

func patchSelection(ctx context.Context, selection string) (string, error) {
	if IsPatchCount(selection) {
		return selection, nil
	}
	base, tip, ok := strings.Cut(selection, "..")
	if !ok || base == "" || tip == "" || strings.HasPrefix(tip, ".") {
		return "", errors.New("expected a patch count such as -3 or an explicit commit range such as HEAD~1..HEAD")
	}
	base, err := ResolveCommit(ctx, base)
	if err != nil {
		return "", fmt.Errorf("resolve patch range base: %w", err)
	}
	tip, err = ResolveCommit(ctx, tip)
	if err != nil {
		return "", fmt.Errorf("resolve patch range tip: %w", err)
	}
	return base + ".." + tip, nil
}

// ApplyPatches passes ordered mail patches to one Git am invocation.
func ApplyPatches(ctx context.Context, patches []string, options OutputOptions) error {
	dir, err := os.MkdirTemp("", "git-nostr.dev-am-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	args := []string{"am"}
	if options.Verbosity == 0 {
		args = append(args, "--quiet")
	}
	args = append(args, "--")
	for i, patch := range patches {
		path := filepath.Join(dir, strconv.Itoa(i))
		if err := os.WriteFile(path, []byte(patch), 0600); err != nil {
			return err
		}
		args = append(args, path)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
