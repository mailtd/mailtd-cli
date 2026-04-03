package cmd

import (
	"github.com/spf13/cobra"
)

var proCmd = &cobra.Command{
	Use:   "pro",
	Short: "Pro account management",
}

func init() {
	rootCmd.AddCommand(proCmd)
}
