package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

type watchEmail struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Subject string `json:"subject"`
	Address string `json:"address"`
}

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "watch",
		Short: "Watch for new emails in real-time",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, cancel := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer cancel()

			target, err := pollerTargetFromConfig()
			if err != nil {
				return err
			}

			msgCh, errCh := startPoller(ctx, target)

			if flagJSON || !term.IsTerminal(int(os.Stdin.Fd())) {
				return watchPlain(ctx, msgCh, errCh)
			}
			return watchInteractive(ctx, cancel, msgCh, errCh)
		},
	})
}

// watchPlain is the streaming output mode.
func watchPlain(ctx context.Context, msgCh <-chan pollMessage, errCh <-chan error) error {
	if !flagJSON {
		fmt.Println(color.Green("Watching for new emails...") + " (Ctrl+C to stop)")
	}

	for {
		select {
		case msg := <-msgCh:
			if flagJSON {
				data, _ := json.Marshal(msg)
				fmt.Println(string(data))
				continue
			}
			subj := msg.Subject
			if subj == "" {
				subj = "(no subject)"
			}
			fmt.Printf("%s %s\n  From: %s  To: %s  %s\n\n",
				color.Green("New:"), color.Bold(subj), msg.From, msg.Address, color.Dim(msg.ID))
		case err := <-errCh:
			return err
		case <-ctx.Done():
			return nil
		}
	}
}

// --- Email detail types ---

type emailDetail struct {
	From        string            `json:"from"`
	Subject     string            `json:"subject"`
	TextBody    string            `json:"text_body"`
	HTMLBody    string            `json:"html_body"`
	CreatedAt   string            `json:"created_at"`
	Attachments []emailAttachment `json:"attachments"`
}

type emailAttachment struct {
	Index       int    `json:"index"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Size        int64  `json:"size"`
}

type detailResult struct {
	detail *emailDetail
	err    error
}

func loadEmailDetail(msgID string) detailResult {
	ap, err := accountPath()
	if err != nil {
		return detailResult{err: err}
	}
	c := newClient()
	data, err := c.Get(ap + "/messages/" + msgID)
	if err != nil {
		return detailResult{err: err}
	}
	var d emailDetail
	if err := json.Unmarshal(data, &d); err != nil {
		return detailResult{err: fmt.Errorf("parsing response: %w", err)}
	}
	return detailResult{detail: &d}
}

func renderEmailDetail(d *emailDetail) {
	fmt.Print("\033[2J\033[H")
	fmt.Printf("%s %s\r\n", color.Bold("From:"), d.From)
	fmt.Printf("%s %s\r\n", color.Bold("Subject:"), d.Subject)
	fmt.Printf("%s %s\r\n", color.Bold("Date:"), color.Dim(d.CreatedAt))
	fmt.Print(color.Dim(strings.Repeat("─", 60)) + "\r\n")

	body := d.TextBody
	if body == "" {
		body = d.HTMLBody
		if body != "" {
			fmt.Printf("%s\r\n", color.Yellow("[HTML content]"))
		}
	}
	if body != "" {
		for _, line := range strings.Split(body, "\n") {
			fmt.Printf("%s\r\n", line)
		}
	}

	if len(d.Attachments) > 0 {
		fmt.Print(color.Dim(strings.Repeat("─", 60)) + "\r\n")
		fmt.Print(color.Bold("Attachments:") + "\r\n")
		for _, a := range d.Attachments {
			fmt.Printf("  [%d] %s %s\r\n", a.Index, color.Cyan(a.Filename),
				color.Dim(fmt.Sprintf("(%s, %s)", a.ContentType, humanSize(a.Size))))
		}
	}

	fmt.Printf("\r\n%s\r\n", color.Dim("Press any key to go back..."))
}

func renderDetailError(err error) {
	fmt.Print("\033[2J\033[H")
	fmt.Printf("%s %v\r\n", color.Red("Error:"), err)
	fmt.Printf("\r\n%s\r\n", color.Dim("Press any key to go back..."))
}

func showEmailDetailSync(msgID string) {
	result := loadEmailDetail(msgID)
	if result.err != nil {
		renderDetailError(result.err)
	} else {
		renderEmailDetail(result.detail)
	}
	b := make([]byte, 1)
	os.Stdin.Read(b)
}

func renderLoading(msgID string) {
	fmt.Print("\033[2J\033[H")
	fmt.Printf("Loading %s...\r\n", color.Dim(shortID(msgID, 8)))
}

// watchInteractive shows a TUI list of received emails with arrow-key navigation.
func watchInteractive(ctx context.Context, cancel context.CancelFunc, msgCh <-chan pollMessage, errCh <-chan error) error {
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return fmt.Errorf("failed to set raw mode: %w", err)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	type keyEvent struct {
		data []byte
		n    int
	}

	localMsgCh := make(chan watchEmail, 16)
	keyCh := make(chan keyEvent, 16)
	detailCh := make(chan detailResult, 1)

	// Bridge pollMessage -> watchEmail
	go func() {
		for {
			select {
			case pm := <-msgCh:
				localMsgCh <- watchEmail{
					ID:      pm.ID,
					From:    pm.From,
					Subject: pm.Subject,
					Address: pm.Address,
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	// Keyboard reader
	go func() {
		buf := make([]byte, 3)
		for {
			n, err := os.Stdin.Read(buf)
			if err != nil {
				return
			}
			cp := make([]byte, n)
			copy(cp, buf[:n])
			keyCh <- keyEvent{data: cp, n: n}
		}
	}()

	var (
		emails   []watchEmail
		selected int
		viewing  bool
		loading  bool
	)

	renderList := func() {
		fmt.Print("\033[2J\033[H")
		fmt.Printf("%s  (%s/%s move, %s read, %s quit)\r\n\r\n",
			color.Green("Watching for new emails..."),
			color.Bold("↑"), color.Bold("↓"), color.Bold("Enter"), color.Bold("q"))

		if len(emails) == 0 {
			fmt.Print(color.Dim("  Waiting for emails...\r\n"))
		} else {
			for i, m := range emails {
				subj := m.Subject
				if subj == "" {
					subj = "(no subject)"
				}
				if i == selected {
					fmt.Printf("%s%s  %s  %s\r\n",
						color.Green("> "), color.Bold(subj), m.From, color.Dim(shortID(m.ID, 8)))
				} else {
					fmt.Printf("  %s  %s  %s\r\n",
						subj, color.Dim(m.From), color.Dim(shortID(m.ID, 8)))
				}
			}
			fmt.Printf("\r\n%s\r\n", color.Dim(fmt.Sprintf("%d emails", len(emails))))
		}
	}

	renderList()

	for {
		select {
		case email := <-localMsgCh:
			emails = append([]watchEmail{email}, emails...)
			if len(emails) > 1 {
				selected++
			}
			if !viewing {
				renderList()
			}

		case result := <-detailCh:
			loading = false
			if result.err != nil {
				renderDetailError(result.err)
			} else {
				renderEmailDetail(result.detail)
			}

		case err := <-errCh:
			fmt.Print("\033[2J\033[H")
			cancel()
			return err

		case <-ctx.Done():
			fmt.Print("\033[2J\033[H")
			return nil

		case key := <-keyCh:
			if viewing && !loading {
				viewing = false
				renderList()
				continue
			}
			if loading {
				continue
			}

			count := len(emails)

			if key.n == 1 {
				switch key.data[0] {
				case 'q', 3: // q or Ctrl+C
					fmt.Print("\033[2J\033[H")
					cancel()
					return nil
				case 13: // Enter
					if count > 0 {
						msgID := emails[selected].ID
						viewing = true
						loading = true
						renderLoading(msgID)
						go func() { detailCh <- loadEmailDetail(msgID) }()
					}
				case 'k':
					if selected > 0 {
						selected--
					}
					renderList()
				case 'j':
					if selected < count-1 {
						selected++
					}
					renderList()
				}
			}
			if key.n == 3 && key.data[0] == 27 && key.data[1] == 91 {
				switch key.data[2] {
				case 65: // Up
					if selected > 0 {
						selected--
					}
					renderList()
				case 66: // Down
					if selected < count-1 {
						selected++
					}
					renderList()
				}
			}
		}
	}
}
