package cmd

import (
	"fmt"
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
			c := newClient()
			path := fmt.Sprintf("%s/messages/%s/attachments/%s", ap, args[0], args[1])
			data, _, err := c.GetRaw(path)
			if err != nil {
				return err
			}
			if output == "" {
				output = fmt.Sprintf("attachment_%s_%s", shortID(args[0], 8), args[1])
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
