// SPDX-License-Identifier: ISC

package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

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
	client, err := relay.NewClient(pool, relays)
	if err != nil {
		return err
	}

	source, err := resolve.GitURL(ctx, repositoryURL, client)
	if err != nil {
		return err
	}
	transport := transport{
		endpoints:   source.Clone,
		upstream:    source.Upstream,
		out:         output,
		address:     source.Address,
		stateClient: client.WithRelays(source.Relays),
		client:      client,
		readOnly:    source.ReadOnly,
		tip:         source.Commit,
	}
	return transport.serve(ctx, bufio.NewScanner(input))
}

type transport struct {
	endpoints   []string
	upstream    string
	endpoint    string
	out         io.Writer
	dryRun      bool
	atomic      bool
	leases      map[string]string
	address     nostr.EntityPointer
	stateClient relay.Client
	client      relay.Client
	signer      nostr.Signer
	readOnly    bool
	tip         string
}

func (t *transport) serve(ctx context.Context, input *bufio.Scanner) error {
	for input.Scan() {
		command, value, _ := strings.Cut(input.Text(), " ")
		var err error
		switch command {
		case "":
			return nil
		case "capabilities":
			if t.readOnly {
				_, err = fmt.Fprint(t.out, "fetch\noption\n\n")
			} else {
				_, err = fmt.Fprint(t.out, "fetch\npush\noption\n\n")
			}
		case "option":
			err = t.option(ctx, value)
		case "list":
			err = t.list(ctx)
		case "fetch", "push":
			var batch []string
			batch, err = readBatch(input, command, value)
			if err == nil {
				if command == "fetch" {
					err = t.fetch(ctx, batch)
				} else {
					err = t.push(ctx, batch)
				}
			}
		default:
			return fmt.Errorf("unsupported remote-helper command %q", command)
		}
		if err != nil {
			return err
		}
	}
	return input.Err()
}

func readBatch(input *bufio.Scanner, command, first string) ([]string, error) {
	batch := []string{first}
	for input.Scan() {
		if input.Text() == "" {
			return batch, nil
		}
		value, ok := strings.CutPrefix(input.Text(), command+" ")
		if !ok {
			return nil, fmt.Errorf("unexpected line in %s batch", command)
		}
		batch = append(batch, value)
	}
	if err := input.Err(); err != nil {
		return nil, err
	}
	return nil, io.ErrUnexpectedEOF
}
