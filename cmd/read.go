package cmd

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "read [message-id]",
		Short: "Read a message",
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
			data, err := c.Get(ap + "/messages/" + msgID)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var msg struct {
				ID          string `json:"id"`
				From        string `json:"from"`
				Subject     string `json:"subject"`
				TextBody    string `json:"text_body"`
				HTMLBody    string `json:"html_body"`
				CreatedAt   string `json:"created_at"`
				Attachments []struct {
					Index       int    `json:"index"`
					Filename    string `json:"filename"`
					ContentType string `json:"content_type"`
					Size        int64  `json:"size"`
				} `json:"attachments"`
			}
			if err := json.Unmarshal(data, &msg); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}

			fmt.Printf("%s %s\n", color.Bold("From:"), msg.From)
			fmt.Printf("%s %s\n", color.Bold("Subject:"), msg.Subject)
			fmt.Printf("%s %s\n", color.Bold("Date:"), color.Dim(msg.CreatedAt))
			fmt.Println(color.Dim(strings.Repeat("-", 60)))

			if msg.TextBody != "" {
				fmt.Println(msg.TextBody)
			} else if msg.HTMLBody != "" {
				fmt.Printf("%s\n", color.Yellow("[HTML content — use 'mailtd source' to download raw EML]"))
				fmt.Println(msg.HTMLBody)
			}

			if len(msg.Attachments) > 0 {
				fmt.Println(color.Dim(strings.Repeat("-", 60)))
				fmt.Println(color.Bold("Attachments:"))
				for _, a := range msg.Attachments {
					fmt.Printf("  [%d] %s %s\n", a.Index, color.Cyan(a.Filename),
						color.Dim(fmt.Sprintf("(%s, %s)", a.ContentType, humanSize(a.Size))))
				}
				fmt.Printf("Download: mailtd attachment %s <index>\n", msgID)
			}
			return nil
		},
	})
}
