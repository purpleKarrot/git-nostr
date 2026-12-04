// SPDX-License-Identifier: ISC

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/resolve"
	"git-nostr.dev/internal/settings"

	"fiatjaf.com/nostr"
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
	relays, err := settings.Relays(ctx)
	if err != nil {
		return err
	}
	pool := nostr.NewPool()
	defer pool.Close("command finished")
	t := transport{
		url:    repositoryURL,
		out:    output,
		leases: make(map[string]string),
		output: git.DefaultOutputOptions(),
	}
	t.client, err = relay.NewClient(pool, relays, func(format string, args ...any) {
		if t.output.Verbosity > 0 {
			fmt.Fprintf(os.Stderr, format, args...)
		}
	})
	if err != nil {
		return err
	}

	return serve(ctx, &t, bufio.NewScanner(input))
}

type transport struct {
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
	output       git.OutputOptions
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
