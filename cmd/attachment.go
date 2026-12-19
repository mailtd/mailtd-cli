package cmd

import (
	"fmt"
	"net/url"
	"os"

	"github.com/spf13/cobra"
)

func init() {
	var output string
	cmd := &cobra.Command{
		Use:   "attachment <message-id> <index>",
		Short: "Download an attachment",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ap, err := accountPath()
			if err != nil {
				return err
			}
			c := activeMailboxClient()
			path := fmt.Sprintf("%s/messages/%s/attachments/%s", ap, url.PathEscape(args[0]), url.PathEscape(args[1]))
			data, err := c.Request(cmd.Context(), "GET", path, nil)
			if err != nil {
				return err
			}
			if output == "" {
				output = fmt.Sprintf("attachment_%s_%s", shortID(url.PathEscape(args[0]), 8), url.PathEscape(args[1]))
			}
			if err := os.WriteFile(output, data, 0644); err != nil {
				return err
			}
			fmt.Printf("Saved to %s (%s)\n", output, humanSize(int64(len(data))))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Output filename")
	rootCmd.AddCommand(cmd)
}
