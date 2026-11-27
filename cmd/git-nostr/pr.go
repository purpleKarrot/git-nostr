// SPDX-License-Identifier: ISC

package main

import "github.com/spf13/cobra"

func newPRCommand() *cobra.Command {
	open := newPROpenCommand()
	cmd := &cobra.Command{
		Use:   "pr",
		Short: "Open, check out, or update a pull request",
		Args:  cobra.NoArgs,
		RunE:  open.RunE,
	}
	cmd.AddCommand(open, newPRCheckoutCommand(), newPRUpdateCommand())
	return cmd
}
