// SPDX-License-Identifier: ISC

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"golang.org/x/term"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/settings"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: git-remote-nostr <remote-name> nostr://<repository-or-nevent>")
		os.Exit(1)
	}
	if err := run(context.Background(), os.Args[2], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, repositoryURL string, input io.Reader, output io.Writer) error {
	repo, err := helperRepository(ctx)
	if err != nil {
		return err
	}
	relays, err := settings.Relays(ctx, repo)
	if err != nil {
		return err
	}
	pool := nostr.NewPool()
	defer pool.Close("command finished")
	t := transport{
		repo:   repo,
		url:    repositoryURL,
		out:    output,
		leases: make(map[string]string),
		output: walter.OutputOptions{Verbosity: 1, Progress: term.IsTerminal(int(os.Stderr.Fd()))},
	}
	t.client = relay.NewClient(pool, relays, func(format string, args ...any) {
		if t.output.Verbosity > 0 {
			fmt.Fprintf(os.Stderr, format, args...)
		}
	})

	return serve(ctx, &t, bufio.NewScanner(input))
}

func helperRepository(ctx context.Context) (*walter.Repository, error) {
	var dir string
	if os.Getenv("GIT_DIR") != "" {
		// Git supplies its per-worktree Git directory to remote helpers.
		// Resolve it before Walter drops repository-local environment variables.
		cmd := exec.CommandContext(ctx, "git", "rev-parse", "--absolute-git-dir")
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("resolve helper Git directory: %w", err)
		}
		dir = strings.TrimSuffix(string(out), "\n")

		// Keep Git's working directory when it already selects this repository.
		// Local URL rewrites can use paths relative to that directory.
		out, err = exec.CommandContext(ctx, "git", "rev-parse", "--resolve-git-dir", ".git").Output()
		if err == nil {
			local, localErr := os.Stat(strings.TrimSuffix(string(out), "\n"))
			explicit, explicitErr := os.Stat(dir)
			if localErr == nil && explicitErr == nil && os.SameFile(local, explicit) {
				dir = ""
			}
		}
	}
	return walter.At(dir, walter.Options{
		Stderr:             os.Stderr,
		Interactive:        true,
		UntrustedTransport: true,
		DeniedProtocols:    []string{"nostr"},
	})
}

type transport struct {
	repo         *walter.Repository
	url          string
	out          io.Writer
	client       relay.Client
	source       *resolve.GitSource
	endpoint     string
	signer       nostr.Signer
	cloning      bool
	dryRun       bool
	atomic       bool
	leases       map[string]string
	output       walter.OutputOptions
	batchCommand string
	batch        []string
}

func serve(ctx context.Context, t *transport, input *bufio.Scanner) error {
	for input.Scan() {
		command, args, _ := strings.Cut(input.Text(), " ")
		if err := dispatch(ctx, t, command, args); err != nil {
			return err
		}
	}
	return input.Err()
}

func dispatch(ctx context.Context, t *transport, command, args string) error {
	switch command {
	case "":
		return t.finish(ctx)
	case "capabilities":
		return t.capabilities()
	case "option":
		return t.option(args)
	case "list":
		return t.list(ctx)
	case "fetch", "push":
		appendRequest(t, command, args)
		return nil
	default:
		return fmt.Errorf("unsupported remote-helper command %q", command)
	}
}

func appendRequest(t *transport, command, arg string) {
	if t.batchCommand != "" && t.batchCommand != command {
		panic("mixed remote-helper batch")
	}
	t.batchCommand = command
	t.batch = append(t.batch, arg)
}

func (t *transport) finish(ctx context.Context) error {
	command, batch := t.batchCommand, t.batch
	t.batchCommand, t.batch = "", nil

	switch command {
	case "":
		return nil
	case "fetch":
		return fetchObjects(ctx, t, batch)
	case "push":
		return pushRefs(ctx, t, batch)
	default:
		panic("invalid batch command")
	}
}

func (t *transport) capabilities() error {
	capabilities := []string{"fetch", "option"}
	if !resolve.IsEventURL(t.url) {
		capabilities = append(capabilities, "push")
	}
	_, err := fmt.Fprint(t.out, strings.Join(capabilities, "\n")+"\n\n")
	return err
}
