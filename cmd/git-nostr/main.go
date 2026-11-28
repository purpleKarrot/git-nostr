// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/settings"

	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"
)

func main() {
	root := &cobra.Command{
		Use:           "git-nostr.dev",
		Short:         "Work with Nostr repositories",
		SilenceUsage:  true,
		SilenceErrors: true,
		Annotations:   map[string]string{cobra.CommandDisplayNameAnnotation: "git nostr"},
	}
	root.CompletionOptions.HiddenDefaultCmd = true
	root.AddCommand(
		newAmCommand(),
		newAnnounceCommand(),
		newCreateCommand(),
		newForkCommand(),
		newInitCommand(),
		newLoginCommand(),
		newPRCommand(),
		newSendPatchCommand(),
	)
	root.SetArgs(normalizePatchCount(os.Args[1:]))
	if err := root.Execute(); err != nil {
		if status, ok := errors.AsType[*exec.ExitError](err); ok {
			if err != status {
				fmt.Fprintln(os.Stderr, err)
			}
			os.Exit(status.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func withClient(
	run func(*cobra.Command, []string, relay.Client) error,
) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		relays, err := settings.Relays(cmd.Context())
		if err != nil {
			return err
		}

		pool := nostr.NewPool()
		defer pool.Close("command finished")

		client, err := relay.NewClient(pool, relays)
		if err != nil {
			return err
		}

		return run(cmd, args, client)
	}
}
