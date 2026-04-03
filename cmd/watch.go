package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"

	"github.com/gorilla/websocket"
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
		Short: "Watch for new emails in real-time (WebSocket)",
		RunE: func(cmd *cobra.Command, args []string) error {
			conn, err := dialWS(cfg.API, activeToken())
			if err != nil {
				return err
			}
			defer conn.Close()

			// Non-interactive mode (pipe / --json)
			if flagJSON || !term.IsTerminal(int(os.Stdin.Fd())) {
				return watchPlain(conn)
			}

			return watchInteractive(conn)
		},
	})
}

// watchPlain is the original streaming output mode.
func watchPlain(conn *websocket.Conn) error {
	var stopped atomic.Bool
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)

	go func() {
		<-sig
		stopped.Store(true)
		conn.Close()
	}()

	if !flagJSON {
		fmt.Println(color.Green("Watching for new emails...") + " (Ctrl+C to stop)")
	}

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			if stopped.Load() {
				return nil
			}
			return fmt.Errorf("connection lost: %w", err)
		}
		if flagJSON {
			fmt.Println(string(msg))
			continue
		}
		var email watchEmail
		if err := json.Unmarshal(msg, &email); err != nil {
			continue
		}
		subj := email.Subject
		if subj == "" {
			subj = "(no subject)"
		}
		fmt.Printf("%s %s\n  From: %s  To: %s  %s\n\n",
			color.Green("New:"), color.Bold(subj), email.From, email.Address, color.Dim(email.ID))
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

// detailResult is sent back from the async loader to the main event loop.
type detailResult struct {
	detail *emailDetail
	err    error
}

// loadEmailDetail fetches a single email. Pure I/O, no rendering, no stdin.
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

// renderEmailDetail draws the email detail screen. No I/O besides stdout.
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

// renderDetailError draws the error screen when loading fails.
func renderDetailError(err error) {
	fmt.Print("\033[2J\033[H")
	fmt.Printf("%s %v\r\n", color.Red("Error:"), err)
	fmt.Printf("\r\n%s\r\n", color.Dim("Press any key to go back..."))
}

// showEmailDetailSync is used by non-event-loop callers (e.g. inbox interactive mode).
// It loads, renders, and waits for a key press on stdin directly.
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

// renderLoading draws a loading indicator.
func renderLoading(msgID string) {
	fmt.Print("\033[2J\033[H")
	fmt.Printf("Loading %s...\r\n", color.Dim(shortID(msgID, 8)))
}

// watchInteractive shows a TUI list of received emails with arrow-key navigation.
// All stdin reads go through a single keyCh goroutine. The main loop uses select
// to handle keys, WebSocket messages, detail loading results, signals, and errors.
func watchInteractive(conn *websocket.Conn) error {
	oldState, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return fmt.Errorf("failed to set raw mode: %w", err)
	}
	defer term.Restore(int(os.Stdin.Fd()), oldState)

	type keyEvent struct {
		data []byte
		n    int
	}

	msgCh    := make(chan watchEmail, 16)
	errCh    := make(chan error, 1)
	keyCh    := make(chan keyEvent, 16)
	detailCh := make(chan detailResult, 1)

	// WebSocket reader — only goroutine that reads conn
	go func() {
		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				errCh <- fmt.Errorf("connection lost: %w", err)
				return
			}
			var email watchEmail
			if err := json.Unmarshal(msg, &email); err != nil {
				continue
			}
			msgCh <- email
		}
	}()

	// Keyboard reader — only goroutine that reads os.Stdin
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

	// Signal handler
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)

	var (
		emails   []watchEmail
		selected int
		viewing  bool    // true = detail or loading screen
		loading  bool    // true = waiting for detailCh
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

	// Single event loop — all state managed here, no stdin reads elsewhere
	for {
		select {
		case email := <-msgCh:
			emails = append([]watchEmail{email}, emails...)
			if len(emails) > 1 {
				selected++
			}
			if !viewing {
				renderList()
			}
			// If viewing/loading, emails updated in memory; user sees it when returning to list

		case result := <-detailCh:
			loading = false
			if result.err != nil {
				renderDetailError(result.err)
			} else {
				renderEmailDetail(result.detail)
			}
			// Stay in viewing=true, wait for any key to go back

		case wsErr := <-errCh:
			fmt.Print("\033[2J\033[H")
			conn.Close()
			return wsErr

		case <-sig:
			fmt.Print("\033[2J\033[H")
			conn.Close()
			return nil

		case key := <-keyCh:
			// --- Detail/loading state: any key returns to list ---
			if viewing && !loading {
				viewing = false
				renderList()
				continue
			}
			if loading {
				// Ignore keys while loading
				continue
			}

			// --- List state ---
			count := len(emails)

			if key.n == 1 {
				switch key.data[0] {
				case 'q', 3: // q or Ctrl+C
					fmt.Print("\033[2J\033[H")
					conn.Close()
					return nil
				case 13: // Enter — load and view selected
					if count > 0 {
						msgID := emails[selected].ID
						viewing = true
						loading = true
						renderLoading(msgID)
						go func() { detailCh <- loadEmailDetail(msgID) }()
					}
				case 'k': // vim up
					if selected > 0 {
						selected--
					}
					renderList()
				case 'j': // vim down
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
