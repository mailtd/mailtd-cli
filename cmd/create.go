package cmd

import (
	"context"
	"crypto/rand"
	"encoding/json"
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

Omit @domain to automatically assign a system/Pro domain, or pass a full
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
		Long: `Create a password-protected mailbox using your personal API token.
Set MAILTD_TOKEN or run 'mailtd auth login' first. Each run creates a new
mailbox and switches to it. Save the password when it appears. The local
config saves the mailbox token, not the password.

Keep the output private. JSON output also includes the mailbox token.`,
		Example: `  mailtd quick
  mailtd whoami
  mailtd inbox`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return runCreate(cmd, "", "") },
	})
}

func runCreate(cmd *cobra.Command, target, password string) error {
	token, err := resolveCreateAuth()
	if err != nil {
		return err
	}
	result, err := createSavedMailbox(cmd.Context(), mailboxClient(token), target, password)
	if err != nil {
		return err
	}
	if flagJSON {
		return writeResult(cmd, result, nil)
	}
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
	fmt.Println("Switched to this mailbox.")
	return nil
}

type createdMailbox struct {
	ID       string `json:"id"`
	Address  string `json:"address"`
	Token    string `json:"token"`
	Password string `json:"password,omitempty"`
}

func createSavedMailbox(ctx context.Context, c *client.Client, target, password string) (*createdMailbox, error) {
	if target == "" {
		target = strings.ToLower(rand.Text()[:10])
	}
	address, err := resolveCreateAddress(ctx, c, target)
	if err != nil {
		return nil, err
	}
	generated := password == ""
	if generated {
		password = rand.Text()
	}
	data, err := c.Request(ctx, "POST", "/accounts", map[string]string{"address": address, "auth_key": deriveAuthKey(address, password)})
	if err != nil {
		return nil, err
	}
	var result createdMailbox
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("parsing mailbox: %w", err)
	}
	if result.ID == "" || result.Address == "" || result.Token == "" {
		return nil, fmt.Errorf("incomplete mailbox creation response")
	}
	if err := cfgAtomicSave(func(next *config.Config) error {
		next.SetMailbox(result.Address, result.Token, result.ID)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("mailbox created but saving config failed: %w", err)
	}
	result.Password = ""
	if generated {
		result.Password = password
	}
	return &result, nil
}
