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
		Use:   "source [message-id]",
		Short: "Download raw EML source",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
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
			ap, err := accountPath()
			if err != nil {
				return err
			}
			c := activeMailboxClient()
			data, err := c.Request(cmd.Context(), "GET", ap+"/messages/"+url.PathEscape(msgID)+"/source", nil)
			if err != nil {
				return err
			}
			if output != "" {
				if err := os.WriteFile(output, data, 0644); err != nil {
					return err
				}
				fmt.Printf("Saved to %s\n", output)
				return nil
			}
			fmt.Print(string(data))
			return nil
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", "", "Save to file")
	rootCmd.AddCommand(cmd)
}
