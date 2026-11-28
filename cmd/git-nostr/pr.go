// SPDX-License-Identifier: ISC

package main

import "github.com/spf13/cobra"

var prCmd = &cobra.Command{
	Use:   "pr",
	Short: "Open, check out, or update a pull request",
	Args:  cobra.NoArgs,
	RunE:  withClient(prOpen),
}

func init() {
	prCmd.AddCommand(prOpenCmd, prCheckoutCmd, prUpdateCmd)
	mainCmd.AddCommand(prCmd)
}
