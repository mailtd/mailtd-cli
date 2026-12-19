package cmd

import (
	"encoding/json"
	"fmt"
	"net/url"

	"github.com/spf13/cobra"
)

var proAccountsCmd = &cobra.Command{
	Use:   "accounts",
	Short: "Manage Pro mailboxes",
}

func init() {
	proCmd.AddCommand(proAccountsCmd)

	// list
	proAccountsCmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List mailboxes under Pro account",
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			data, err := c.Request(cmd.Context(), "GET", "/user/accounts", nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				Accounts []struct {
					ID        string `json:"id"`
					Address   string `json:"address"`
					Quota     int64  `json:"quota"`
					Used      int64  `json:"used"`
					CreatedAt string `json:"created_at"`
				} `json:"accounts"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			if len(resp.Accounts) == 0 {
				fmt.Println("No mailboxes.")
				return nil
			}
			for _, a := range resp.Accounts {
				fmt.Printf("  %s  %s  (%s / %s)\n", shortID(a.ID, 8), a.Address, humanSize(a.Used), humanSize(a.Quota))
			}
			return nil
		},
	})

	// delete
	proAccountsCmd.AddCommand(&cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a mailbox",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			if _, err := c.Request(cmd.Context(), "DELETE", "/user/accounts/"+url.PathEscape(args[0]), nil); err != nil {
				return err
			}
			fmt.Println("Mailbox deleted.")
			return nil
		},
	})

	// reset-password
	var rpStdin bool
	rpCmd := &cobra.Command{
		Use:   "reset-password <id> [new-password]",
		Short: "Reset a mailbox password",
		Args:  cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			var positional string
			if len(args) >= 2 {
				positional = args[1]
			}
			password, err := readPassword(positional, rpStdin, "New password")
			if err != nil {
				return err
			}
			c := newProClient()
			body := map[string]string{"password": password}
			_, err = c.Request(cmd.Context(), "PUT", "/user/accounts/"+url.PathEscape(args[0])+"/reset-password", body)
			if err != nil {
				return err
			}
			fmt.Println("Password reset.")
			return nil
		},
	}
	rpCmd.Flags().BoolVar(&rpStdin, "password-stdin", false, "Read password from stdin")
	proAccountsCmd.AddCommand(rpCmd)

	// messages
	var page int
	msgCmd := &cobra.Command{
		Use:   "messages <id>",
		Short: "List messages for a mailbox",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newProClient()
			path := fmt.Sprintf("/user/accounts/%s/messages?page=%d", url.PathEscape(args[0]), page)
			data, err := c.Request(cmd.Context(), "GET", path, nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				Messages []struct {
					ID        string `json:"id"`
					From      string `json:"from"`
					Subject   string `json:"subject"`
					CreatedAt string `json:"created_at"`
				} `json:"messages"`
				Page int `json:"page"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			if len(resp.Messages) == 0 {
				fmt.Println("No messages.")
				return nil
			}
			for _, m := range resp.Messages {
				subj := m.Subject
				if subj == "" {
					subj = "(no subject)"
				}
				fmt.Printf("[%s] %s\n  From: %s  Date: %s\n\n", shortID(m.ID, 8), subj, m.From, m.CreatedAt)
			}
			return nil
		},
	}
	msgCmd.Flags().IntVar(&page, "page", 1, "Page number")
	proAccountsCmd.AddCommand(msgCmd)
}
