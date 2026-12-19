package cmd

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

func init() {
	cmd := &cobra.Command{
		Use:     "whoami",
		Aliases: []string{"me"},
		Short:   "Show current mailbox info",
		RunE: func(cmd *cobra.Command, args []string) error {
			ap, err := accountPath()
			if err != nil {
				return err
			}
			c := activeMailboxClient()
			data, err := c.Request(cmd.Context(), "GET", ap, nil)
			if err != nil {
				return err
			}
			if flagJSON {
				fmt.Println(string(data))
				return nil
			}
			var resp struct {
				ID        string `json:"id"`
				Address   string `json:"address"`
				Quota     int64  `json:"quota"`
				Used      int64  `json:"used"`
				CreatedAt string `json:"created_at"`
			}
			if err := json.Unmarshal(data, &resp); err != nil {
				return fmt.Errorf("parsing response: %w", err)
			}
			fmt.Printf("Address:  %s\n", resp.Address)
			fmt.Printf("ID:       %s\n", resp.ID)
			fmt.Printf("Quota:    %s / %s\n", humanSize(resp.Used), humanSize(resp.Quota))
			fmt.Printf("Created:  %s\n", resp.CreatedAt)
			return nil
		},
	}
	rootCmd.AddCommand(cmd)
}

func humanSize(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
