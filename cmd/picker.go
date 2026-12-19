package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/mailtd/mailtd-cli/internal/color"
	"golang.org/x/term"
)

type emailItem struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Subject string `json:"subject"`
}

// pickEmail fetches inbox and lets the user arrow-key select a message.
// Returns the selected email ID. If not interactive, returns an error.
func pickEmail(ctx context.Context) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", fmt.Errorf("message ID required")
	}

	ap, err := accountPath()
	if err != nil {
		return "", err
	}
	c := activeMailboxClient()
	data, err := c.Request(ctx, "GET", ap+"/messages?page=1", nil)
	if err != nil {
		return "", err
	}
	var resp struct {
		Messages []emailItem `json:"messages"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", fmt.Errorf("parsing response: %w", err)
	}
	if len(resp.Messages) == 0 {
		return "", fmt.Errorf("no messages in inbox")
	}

	// Render interactive picker
	selected := 0
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return "", fmt.Errorf("failed to set raw mode: %w", err)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	buf := make([]byte, 3)
	for {
		// Clear screen and render list
		fmt.Print("\033[2J\033[H")
		fmt.Printf("Select a message  (%s/%s move, %s select, %s cancel)\r\n\r\n",
			color.Bold("↑"), color.Bold("↓"), color.Bold("Enter"), color.Bold("q"))
		for i, m := range resp.Messages {
			subj := m.Subject
			if subj == "" {
				subj = "(no subject)"
			}
			cursor := "  "
			if i == selected {
				cursor = color.Green("> ")
				fmt.Printf("%s%s  %s  %s\r\n",
					cursor, color.Bold(subj), m.From, color.Dim(m.ID))
			} else {
				fmt.Printf("%s%s  %s  %s\r\n",
					cursor, subj, color.Dim(m.From), color.Dim(m.ID))
			}
		}
		fmt.Printf("\r\n%s\r\n", color.Dim(strconv.Itoa(len(resp.Messages))+" messages"))

		n, err := os.Stdin.Read(buf)
		if err != nil {
			return "", err
		}
		if n == 1 {
			switch buf[0] {
			case 'q', 3: // q or Ctrl+C
				fmt.Print("\033[2J\033[H")
				return "", fmt.Errorf("cancelled")
			case 13: // Enter
				return resp.Messages[selected].ID, nil
			case 'k': // vim up
				if selected > 0 {
					selected--
				}
			case 'j': // vim down
				if selected < len(resp.Messages)-1 {
					selected++
				}
			}
		}
		if n == 3 && buf[0] == 27 && buf[1] == 91 {
			switch buf[2] {
			case 65: // Up
				if selected > 0 {
					selected--
				}
			case 66: // Down
				if selected < len(resp.Messages)-1 {
					selected++
				}
			}
		}
	}
}
