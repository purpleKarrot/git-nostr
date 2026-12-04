// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"git-nostr.dev/internal/git"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/settings"

	"fiatjaf.com/nostr"
	"github.com/spf13/cobra"
)

var mainCmd = &cobra.Command{
	Use:               "git-nostr",
	Short:             "Work with Nostr repositories",
	SilenceUsage:      true,
	SilenceErrors:     true,
	CompletionOptions: cobra.CompletionOptions{HiddenDefaultCmd: true},
	Annotations: map[string]string{
		cobra.CommandDisplayNameAnnotation: "git nostr",
	},
}

var (
	quiet      bool
	verbose    int
	progress   bool
	noProgress bool
)

func init() {
	flags := mainCmd.PersistentFlags()
	flags.BoolVarP(&quiet, "quiet", "q", false, "suppress Git informational output")
	flags.CountVarP(&verbose, "verbose", "v", "increase Git verbosity")
	flags.BoolVar(&progress, "progress", git.DefaultOutputOptions().Progress, "enable Git progress reporting")
	flags.BoolVar(&noProgress, "no-progress", false, "disable Git progress reporting")
}

func commandOutput(cmd *cobra.Command) git.OutputOptions {
	options := git.OutputOptions{Verbosity: 1 + verbose, Progress: progress}
	if quiet {
		options.Verbosity = 0
		if !cmd.Flags().Changed("progress") {
			options.Progress = false
		}
	}
	if noProgress {
		options.Progress = false
	}
	return options
}

func main() {
	mainCmd.SetArgs(normalizePatchCount(os.Args[1:]))
	if err := mainCmd.Execute(); err != nil {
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

		client, err := relay.NewClient(pool, relays, func(format string, args ...any) {
			if commandOutput(cmd).Verbosity > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), format, args...)
			}
		})
		if err != nil {
			return err
		}

		return run(cmd, args, client)
	}
}
