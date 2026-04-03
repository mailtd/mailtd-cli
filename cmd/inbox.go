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
		Use:   "inbox",
		Short: "List messages in the mailbox",
		RunE: func(cmd *cobra.Command, args []string) error {
			ap, err := accountPath()
			if err != nil {
				return err
			}
			c := newClient()
			path := fmt.Sprintf("%s/messages?page=%d", ap, page)
			data, err := c.Get(path)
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
						showEmailDetailSync(msgID)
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
