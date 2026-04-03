package cmd

import (
	"fmt"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "logout",
		Short: "Remove current mailbox from saved accounts",
		RunE: func(cmd *cobra.Command, args []string) error {
			if cfg.ActiveMailbox == "" {
				fmt.Println("No active mailbox.")
				return nil
			}
			addr := cfg.ActiveMailbox
			cfg.RemoveMailbox(addr)
			if err := cfg.Save(); err != nil {
				return fmt.Errorf("saving config: %w", err)
			}
			fmt.Printf("Removed: %s\n", addr)
			return nil
		},
	})
}
