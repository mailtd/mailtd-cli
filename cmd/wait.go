package cmd

import (
	"fmt"
	"math"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

func init() {
	var timeout float64
	var subject, from string
	wait := &cobra.Command{
		Use:   "wait [account_id]",
		Short: "Wait for a matching email, or the next new email in the active mailbox",
		Long: "With an account ID, search the first page for a match, including existing mail. " +
			"Without an ID, wait only for new mail in the active mailbox, indefinitely unless --timeout is set.",
		Example: `  mailtd wait --timeout 60
  mailtd wait --subject "Sign in" --timeout 30
  mailtd wait "$ACCOUNT_ID" --from example.com --timeout 30`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			nanos := timeout * float64(time.Second)
			if math.IsNaN(nanos) || nanos < 1 || nanos >= float64(math.MaxInt64) {
				return usageError("--timeout must be a positive duration in seconds")
			}
			ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			if len(args) == 1 {
				api, err := personalAccountClient(args[0])
				if err != nil {
					return err
				}
				msg, err := api.WaitForAccountEmail(ctx, args[0], client.AccountWaitOptions{
					Timeout: time.Duration(nanos), Subject: subject, Sender: from,
				})
				return writeResult(cmd, map[string]any{"found": msg != nil, "message": msg}, err)
			}

			target, err := pollerTargetFromConfig()
			if err != nil {
				return err
			}

			matching := cmd.Flags().Changed("timeout") || subject != "" || from != ""
			if !matching && !flagJSON {
				fmt.Println("Waiting for new email...")
			}

			var deadline <-chan time.Time
			if cmd.Flags().Changed("timeout") {
				timer := time.NewTimer(time.Duration(nanos))
				defer timer.Stop()
				deadline = timer.C
			}
			wantSubject, wantFrom := strings.ToLower(subject), strings.ToLower(from)
			msgCh, errCh := startPoller(ctx, target)

			for {
				select {
				case msg := <-msgCh:
					if matching {
						if !strings.Contains(strings.ToLower(msg.Subject), wantSubject) ||
							!strings.Contains(strings.ToLower(msg.From), wantFrom) {
							continue
						}
						return writeResult(cmd, map[string]any{"found": true, "message": msg}, nil)
					}
					if flagJSON {
						return writeResult(cmd, msg, nil)
					}
					fmt.Printf("New email received!\n")
					fmt.Printf("ID:      %s\n", msg.ID)
					fmt.Printf("From:    %s\n", msg.From)
					fmt.Printf("Subject: %s\n", msg.Subject)
					fmt.Printf("\nUse 'mailtd read %s' to read the full message.\n", msg.ID)
					return nil
				case err := <-errCh:
					return err
				case <-deadline:
					return writeResult(cmd, map[string]any{"found": false, "message": nil}, nil)
				case <-ctx.Done():
					return nil
				}
			}
		},
	}
	wait.Flags().Float64Var(&timeout, "timeout", 30, "Timeout in seconds (default applies to positional account IDs)")
	wait.Flags().StringVar(&subject, "subject", "", "Case-insensitive subject substring")
	wait.Flags().StringVar(&from, "from", "", "Case-insensitive sender substring")
	rootCmd.AddCommand(wait)
}
