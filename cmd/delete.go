package cmd

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// Legacy commands concatenate IDs into paths. Keep a malformed ID from
// changing the resource being deleted, including IDs from a picker or config.
func checkDeleteID(id string) error {
	switch strings.TrimSpace(id) {
	case "", ".", "..":
		return usageError("invalid deletion target")
	}
	if strings.ContainsAny(id, "/\\?#%") {
		return usageError("invalid deletion target")
	}
	return nil
}

func savedDeleteTarget() (path, id string, err error) {
	// Saved-mailbox clients use cfg.API. Never silently delete on a different
	// server when the caller supplied a v2 base URL.
	if flagBaseURL != "" && strings.TrimRight(flagBaseURL, "/") != strings.TrimRight(cfg.API, "/") {
		return "", "", usageError("use --api to select the server for delete-account or delete-msg")
	}
	path, err = accountPath()
	if err != nil {
		return "", "", err
	}
	id = strings.TrimPrefix(path, "/accounts/")
	return path, id, checkDeleteID(id)
}

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "delete <account_id> <message_id>",
		Short: "Delete one message. To delete a mailbox use accounts delete",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := personalAccountClient(args[0])
			if err != nil {
				return err
			}
			if err := api.DeleteAccountMessage(cmd.Context(), args[0], args[1]); err != nil {
				return err
			}
			return writeResult(cmd, map[string]any{"deleted": true, "account_id": args[0], "message_id": args[1]}, nil)
		},
	})

	accountsCmd.AddCommand(&cobra.Command{
		Use:   "delete <account_id>",
		Short: "Delete a personal mailbox and all its messages",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			api, err := personalAccountClient(args[0])
			if err != nil {
				return err
			}
			if err := api.DeleteAccount(cmd.Context(), args[0]); err != nil {
				return err
			}
			return writeResult(cmd, map[string]any{"deleted": true, "account_id": args[0]}, nil)
		},
	})

	rootCmd.AddCommand(&cobra.Command{
		Use:   "delete-msg [message-id]",
		Short: "Delete a message",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ap, _, err := savedDeleteTarget()
			if err != nil {
				return err
			}
			var msgID string
			if len(args) > 0 {
				msgID = args[0]
			} else {
				id, err := pickEmail(cmd.Context())
				if err != nil {
					return err
				}
				msgID = id
			}
			if err := checkDeleteID(msgID); err != nil {
				return err
			}
			c := activeMailboxClient()
			if _, err := c.Request(cmd.Context(), "DELETE", ap+"/messages/"+msgID, nil); err != nil {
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
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ap, label, err := savedDeleteTarget()
			if err != nil {
				return err
			}
			deleteActive := flagToken == "" && cfg.ActiveMailbox != "" &&
				(label == cfg.ActiveMailbox || label == cfg.ActiveAccountID())
			if deleteActive {
				label = cfg.ActiveMailbox
			}
			if !confirmAction(fmt.Sprintf("Delete %s and all its messages?", label), yes) {
				fmt.Println("Aborted.")
				return nil
			}

			c := activeMailboxClient()
			if _, err := c.Request(cmd.Context(), "DELETE", ap, nil); err != nil {
				return err
			}

			// Only update local config when deleting the saved active mailbox.
			if deleteActive {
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
