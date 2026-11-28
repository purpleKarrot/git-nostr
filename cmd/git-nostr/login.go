// SPDX-License-Identifier: ISC

package main

import (
	"fmt"

	"git-nostr.dev/internal/hosting"

	"github.com/spf13/cobra"
)

var loginCmd = &cobra.Command{
	Use:       "login <provider>",
	Short:     "Sign in to a hosting provider",
	Args:      cobra.ExactArgs(1),
	ValidArgs: []string{"github"},
	RunE:      login,
}

func init() {
	mainCmd.AddCommand(loginCmd)
}

func login(cmd *cobra.Command, args []string) error {
	if args[0] != "github" {
		return fmt.Errorf("unsupported login provider %q; use github", args[0])
	}

	account, err := hosting.LoginGitHub(cmd.Context(), cmd.OutOrStdout())
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Signed in to GitHub as %s\n", account)
	return err
}
