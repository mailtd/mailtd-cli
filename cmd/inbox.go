package cmd

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func init() {
	var page int
	cmd := &cobra.Command{
		Use:   "inbox [account_id]",
		Short: "List messages in a personal mailbox or the active mailbox",
		Long: `Open the active mailbox created by 'mailtd quick' or 'mailtd create'.
In a terminal, select a message with the arrow keys and press Enter to read it.
For a different personal mailbox, use its ID from 'mailtd accounts list'.`,
		Example: `  mailtd inbox
  mailtd inbox --page 2 --json
  mailtd inbox "$ACCOUNT_ID"`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if page <= 0 {
				return usageError("--page must be positive")
			}
			if len(args) == 1 {
				api, err := personalAccountClient(args[0])
				if err != nil {
					return err
				}
				requestPage := 0 // Leave the API default unset unless requested.
				if cmd.Flags().Changed("page") {
					requestPage = page
				}
				data, err := api.ListAccountMessages(cmd.Context(), args[0], requestPage)
				return writeResult(cmd, data, err)
			}
			ap, err := accountPath()
			if err != nil {
				return err
			}
			c := activeMailboxClient()
			path := fmt.Sprintf("%s/messages?page=%d", ap, page)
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
					ID          string `json:"id"`
					From        string `json:"from"`
					Subject     string `json:"subject"`
					PreviewText string `json:"preview_text"`
					CreatedAt   string `json:"created_at"`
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

			// Non-interactive: plain list
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				for _, m := range resp.Messages {
					subj := m.Subject
					if subj == "" {
						subj = color.Dim("(no subject)")
					} else {
						subj = color.Bold(subj)
					}
					fmt.Printf("%s\n  From: %s  %s  %s\n\n",
						subj, m.From, color.Dim(m.CreatedAt), color.Dim(m.ID))
				}
				fmt.Printf("Page %d", resp.Page)
				if len(resp.Messages) == 30 {
					fmt.Printf(" (more: mailtd inbox --page %d)", resp.Page+1)
				}
				fmt.Println()
				return nil
			}

			// Interactive mode
			selected := 0
			oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
			if err != nil {
				return fmt.Errorf("failed to set raw mode: %w", err)
			}
			defer term.Restore(int(os.Stdin.Fd()), oldState)

			renderInbox := func() {
				fmt.Print("\033[2J\033[H")
				fmt.Printf("Inbox page %d  (%s/%s move, %s read, %s quit)\r\n\r\n",
					resp.Page,
					color.Bold("↑"), color.Bold("↓"), color.Bold("Enter"), color.Bold("q"))
				for i, m := range resp.Messages {
					subj := m.Subject
					if subj == "" {
						subj = "(no subject)"
					}
					if i == selected {
						fmt.Printf("%s%s  %s  %s\r\n",
							color.Green("> "), color.Bold(subj), m.From, color.Dim(m.CreatedAt))
					} else {
						fmt.Printf("  %s  %s  %s\r\n",
							subj, color.Dim(m.From), color.Dim(m.CreatedAt))
					}
				}
				fmt.Printf("\r\n%s\r\n", color.Dim(fmt.Sprintf("%d messages", len(resp.Messages))))
			}

			renderInbox()

			buf := make([]byte, 3)
			for {
				n, err := os.Stdin.Read(buf)
				if err != nil {
					return nil
				}
				count := len(resp.Messages)
				if n == 1 {
					switch buf[0] {
					case 'q', 3: // q or Ctrl+C
						fmt.Print("\033[2J\033[H")
						return nil
					case 13: // Enter — read selected
						msgID := resp.Messages[selected].ID
						showEmailDetailSync(cmd.Context(), msgID)
						renderInbox()
					case 'k':
						if selected > 0 {
							selected--
						}
						renderInbox()
					case 'j':
						if selected < count-1 {
							selected++
						}
						renderInbox()
					}
				}
				if n == 3 && buf[0] == 27 && buf[1] == 91 {
					switch buf[2] {
					case 65: // Up
						if selected > 0 {
							selected--
						}
						renderInbox()
					case 66: // Down
						if selected < count-1 {
							selected++
						}
						renderInbox()
					}
				}
			}
		},
	}
	cmd.Flags().IntVar(&page, "page", 1, "Page number")
	rootCmd.AddCommand(cmd)
}
