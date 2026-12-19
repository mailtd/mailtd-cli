package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/mailtd/mailtd-cli/internal/color"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "watch",
		Short: "Watch the active mailbox for new messages",
		Long: `Check the active mailbox every two seconds for new arrivals.
Start watch before sending a test email. Use 'mailtd inbox' for earlier mail.
Use the arrow keys and Enter to read a message. Press q in the list or Ctrl+C
to stop. With --json, each new arrival is printed on its own line.`,
		Example: `  mailtd watch
  mailtd watch --json`,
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
			return watchInteractive(ctx, msgCh, errCh)
		},
	})
}

// watchPlain is the streaming output mode.
func watchPlain(ctx context.Context, msgCh <-chan pollMessage, errCh <-chan error) error {
	enc := json.NewEncoder(os.Stdout)
	if !flagJSON {
		fmt.Println(color.Green("Watching for new emails...") + " (Ctrl+C to stop)")
	}

	for {
		select {
		case msg := <-msgCh:
			if flagJSON {
				if err := enc.Encode(msg); err != nil {
					return err
				}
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
	Sender      string            `json:"sender"`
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

func loadEmailDetail(ctx context.Context, msgID string) detailResult {
	ap, err := accountPath()
	if err != nil {
		return detailResult{err: err}
	}
	c := activeMailboxClient()
	data, err := c.Request(ctx, "GET", ap+"/messages/"+url.PathEscape(msgID), nil)
	if err != nil {
		return detailResult{err: err}
	}
	var d emailDetail
	if err := json.Unmarshal(data, &d); err != nil {
		return detailResult{err: fmt.Errorf("parsing response: %w", err)}
	}
	if d.From == "" {
		d.From = d.Sender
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

func showEmailDetailSync(ctx context.Context, msgID string) {
	result := loadEmailDetail(ctx, msgID)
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

// Keep only recent deliveries in the TUI. Streaming consumers
// receive every message, regardless of the interactive history limit.
const watchHistoryLimit = 100

type watchHistory struct {
	rows                  [watchHistoryLimit]pollMessage
	head, count, selected int
}

func (h *watchHistory) add(msg pollMessage, viewing bool) {
	h.head = (h.head + len(h.rows) - 1) % len(h.rows)
	h.rows[h.head] = msg
	h.count = min(h.count+1, len(h.rows))
	// Follow new deliveries at the top. While browsing, keep the same
	// message selected until it falls out of the history.
	if viewing || h.selected > 0 {
		h.selected = min(h.selected+1, h.count-1)
	}
}

func (h *watchHistory) at(i int) pollMessage {
	return h.rows[(h.head+i)%len(h.rows)]
}

// watchInteractive shows a TUI list of received emails with arrow-key navigation.
func watchInteractive(ctx context.Context, msgCh <-chan pollMessage, errCh <-chan error) error {
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return fmt.Errorf("failed to set raw mode: %w", err)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	type keyEvent struct {
		data [3]byte
		n    int
		err  error
	}
	keyCh := make(chan keyEvent)
	detailCh := make(chan detailResult, 1)
	go func() {
		for ctx.Err() == nil {
			var key keyEvent
			key.n, key.err = os.Stdin.Read(key.data[:])
			select {
			case keyCh <- key:
			case <-ctx.Done():
				return
			}
			if key.err != nil {
				return
			}
		}
	}()

	var history watchHistory
	var viewing, loading bool
	renderList := func() {
		fmt.Print("\033[2J\033[H")
		fmt.Printf("%s  (%s/%s move, %s read, %s quit)\r\n\r\n",
			color.Green("Watching for new emails..."),
			color.Bold("↑"), color.Bold("↓"), color.Bold("Enter"), color.Bold("q"))

		if history.count == 0 {
			fmt.Print(color.Dim("  Waiting for emails...\r\n"))
		} else {
			// Leave room for the title, footer and their blank lines.
			visible := history.count
			if _, height, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
				visible = min(visible, max(1, height-5))
			}
			first := max(0, history.selected-visible+1)
			for i := first; i < first+visible; i++ {
				m := history.at(i)
				subj := m.Subject
				if subj == "" {
					subj = "(no subject)"
				}
				if i == history.selected {
					fmt.Printf("%s%s  %s  %s\r\n",
						color.Green("> "), color.Bold(subj), m.From, color.Dim(shortID(m.ID, 8)))
				} else {
					fmt.Printf("  %s  %s  %s\r\n",
						subj, color.Dim(m.From), color.Dim(shortID(m.ID, 8)))
				}
			}
			fmt.Printf("\r\n%s\r\n", color.Dim(fmt.Sprintf("%d emails", history.count)))
		}
	}

	renderList()

	for {
		select {
		case email := <-msgCh:
			history.add(email, viewing)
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
			return err

		case <-ctx.Done():
			fmt.Print("\033[2J\033[H")
			return nil

		case key := <-keyCh:
			if key.err != nil {
				return key.err
			}
			if key.n == 1 && key.data[0] == 3 { // Ctrl+C, including during a detail request.
				fmt.Print("\033[2J\033[H")
				return nil
			}
			if viewing && !loading {
				viewing = false
				renderList()
				continue
			}
			if loading {
				continue
			}
			switch string(key.data[:key.n]) {
			case "q":
				fmt.Print("\033[2J\033[H")
				return nil
			case "\r":
				if history.count > 0 {
					msgID := history.at(history.selected).ID
					viewing, loading = true, true
					renderLoading(msgID)
					go func() { detailCh <- loadEmailDetail(ctx, msgID) }()
				}
			case "k", "\x1b[A":
				if history.selected > 0 {
					history.selected--
					renderList()
				}
			case "j", "\x1b[B":
				if history.selected < history.count-1 {
					history.selected++
					renderList()
				}
			}
		}
	}
}
