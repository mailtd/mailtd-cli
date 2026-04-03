package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "delete-msg [message-id]",
		Short: "Delete a message",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var msgID string
			if len(args) > 0 {
				msgID = args[0]
			} else {
				id, err := pickEmail()
				if err != nil {
					return err
				}
				msgID = id
			}
			ap, err := accountPath()
			if err != nil {
				return err
			}
			c := newClient()
			if err := c.Delete(ap + "/messages/" + msgID); err != nil {
				return err
			}
			fmt.Println("Message deleted.")
			return nil
		},
	})

	var yes bool
	delAccCmd := &cobra.Command{
		Use:   "delete-account",
		Short: "Delete current mailbox and all messages",
		RunE: func(cmd *cobra.Command, args []string) error {
			tokenOverride := flagToken != "" || os.Getenv("MAILTD_TOKEN") != ""

			if !tokenOverride && cfg.ActiveMailbox == "" {
				return fmt.Errorf("no active mailbox")
			}

			label := cfg.ActiveMailbox
			if tokenOverride {
				label = "(token-provided account)"
			}
			if !confirmAction(fmt.Sprintf("Delete %s and all its messages?", label), yes) {
				fmt.Println("Aborted.")
				return nil
			}

			ap, apErr := accountPath()
			if apErr != nil {
				return apErr
			}
			c := newClient()
			if err := c.Delete(ap); err != nil {
				return err
			}

			// Only update local config when deleting the saved active mailbox.
			if !tokenOverride && cfg.ActiveMailbox != "" {
				addr := cfg.ActiveMailbox
				cfg.RemoveMailbox(addr)
				if err := cfg.Save(); err != nil {
					return fmt.Errorf("saving config: %w", err)
				}
				fmt.Printf("Deleted: %s\n", addr)
			} else {
				fmt.Println("Account deleted.")
			}
			return nil
		},
	}
	delAccCmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation")
	rootCmd.AddCommand(delAccCmd)
}
