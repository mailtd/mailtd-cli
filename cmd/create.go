package cmd

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/mailtd/mailtd-cli/internal/config"
	"github.com/spf13/cobra"
)

func init() {
	var pwStdin bool
	cmd := &cobra.Command{
		Use:   "create <username-or-address> [password]",
		Short: "Create a new email address (omitting @domain auto-assigns one)",
		Long: `Create a new email address.

Without a personal API token, creation uses local proof of work.
Omit @domain to automatically assign a system domain, or pass a full
address (e.g. alice@custom.com) for a Pro custom domain.

Examples:
  mailtd create alice
  mailtd create alice --password-stdin
  mailtd create alice@custom.com`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			password, err := readCreatePassword(args[1:], pwStdin)
			if err != nil {
				return err
			}
			return runCreate(cmd, args[0], password)
		},
	}
	cmd.Flags().BoolVar(&pwStdin, "password-stdin", false, "Read password from stdin")
	rootCmd.AddCommand(cmd)
	rootCmd.AddCommand(&cobra.Command{
		Use:   "quick",
		Short: "Create a random mailbox and make it active",
		Long: `Create a password-protected mailbox. Without a personal API token, the CLI
solves the server's proof of work locally. Each run selects a new mailbox
with a six-character password containing uppercase and lowercase letters
and digits. Save it now. The local config saves only the mailbox token.

Keep the output private. JSON output also includes the mailbox token.`,
		Example: `  mailtd quick
  mailtd whoami
  mailtd inbox`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runCreate(cmd, "", "") },
	})
}

func runCreate(cmd *cobra.Command, target, password string) error {
	result, err := createSavedMailbox(cmd.Context(), target, password)
	if err != nil {
		return err
	}
	if flagJSON {
		if err := writeResult(cmd, result, nil); err != nil {
			return err
		}
	} else {
		if target == "" {
			fmt.Printf("%s  %s\n", color.Bold("Address:"), color.Green(result.Address))
		} else {
			fmt.Printf("%s %s\n", color.Green("Created:"), result.Address)
		}
		if result.Password != "" {
			fmt.Printf("%s %s\n", color.Bold("Password:"), result.Password)
		}
		if target != "" {
			fmt.Printf("ID:       %s\n", color.Dim(result.ID))
		}
	}
	if result.SaveError != "" {
		return errors.New(result.SaveError)
	}
	if !flagJSON {
		fmt.Println("Switched to this mailbox.")
	}
	return nil
}

type createdMailbox struct {
	client.MailboxCredentials
	Password  string `json:"password,omitempty"`
	SaveError string `json:"save_error,omitempty"`
}

func createSavedMailbox(ctx context.Context, target, password string) (*createdMailbox, error) {
	c := newProClient()
	quick := target == ""
	if quick {
		target = strings.ToLower(rand.Text()[:10])
	}
	address, err := resolveCreateAddress(ctx, c, target)
	if err != nil {
		return nil, err
	}
	generated := password == ""
	if generated && quick {
		password, err = quickPassword()
		if err != nil {
			return nil, err
		}
	} else if generated {
		password = rand.Text()
	}
	credentials, err := c.CreateSavedAccount(ctx, address, deriveAuthKey(address, password))
	if err != nil {
		return nil, err
	}
	result := &createdMailbox{MailboxCredentials: credentials}
	if generated {
		result.Password = password
	}
	if err := cfgAtomicSave(func(next *config.Config) error {
		next.SetMailbox(result.Address, result.Token, result.ID)
		return nil
	}); err != nil {
		// Creation already succeeded. Preserve the one-time password for recovery.
		result.SaveError = fmt.Sprintf("mailbox created but not saved or activated: %v. Save the credentials now; do not repeat creation", err)
	}
	return result, nil
}
