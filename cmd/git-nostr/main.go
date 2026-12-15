// SPDX-License-Identifier: ISC

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"

	"chorse.dev/walter"
	"fiatjaf.com/nostr"
	"fiatjaf.com/nostr/nip34"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"git-nostr.dev/internal/metadata"
	"git-nostr.dev/internal/relay"
	"git-nostr.dev/internal/settings"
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
	flags.BoolVar(&progress, "progress", term.IsTerminal(int(os.Stderr.Fd())), "enable Git progress reporting")
	flags.BoolVar(&noProgress, "no-progress", false, "disable Git progress reporting")
}

func commandOutput(cmd *cobra.Command) walter.OutputOptions {
	options := walter.OutputOptions{Verbosity: 1 + verbose, Progress: progress}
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

func gitOptions(cmd *cobra.Command) walter.Options {
	return walter.Options{
		Stdin: cmd.InOrStdin(), Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr(),
		Interactive: true,
	}
}

func editMetadata(cmd *cobra.Command, repo *walter.Repository, initial nip34.Repository) (nip34.Repository, error) {
	options := gitOptions(cmd)
	options.Stdout = options.Stderr
	editor, err := walter.At(repo.Dir(), options)
	if err != nil {
		return nip34.Repository{}, err
	}
	return metadata.Edit(cmd.Context(), editor, initial)
}

type clientCommand func(*cobra.Command, []string, *walter.Repository, relay.Client) error

func withClient(run clientCommand) func(*cobra.Command, []string) error {
	return withRepositoryClient(run, false)
}

func withUntrustedTransport(run clientCommand) func(*cobra.Command, []string) error {
	return withRepositoryClient(run, true)
}

func withRepositoryClient(run clientCommand, untrustedTransport bool) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		options := gitOptions(cmd)
		if untrustedTransport {
			options.UntrustedTransport = true
			options.DeniedProtocols = []string{"nostr"}
		}
		repo, err := walter.At("", options)
		if err != nil {
			return err
		}
		relays, err := settings.Relays(cmd.Context(), repo)
		if err != nil {
			return err
		}

		pool := nostr.NewPool()
		defer pool.Close("command finished")

		client := relay.NewClient(pool, relays, func(format string, args ...any) {
			if commandOutput(cmd).Verbosity > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), format, args...)
			}
		})

		return run(cmd, args, repo, client)
	}
}
