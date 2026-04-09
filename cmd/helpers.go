package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/mailtd/mailtd-cli/internal/client"
	"golang.org/x/crypto/argon2"
	"golang.org/x/term"
)

// deriveAuthKey computes Argon2id(password, salt=SHA256(address)).
// Parameters match the Web frontend: time=3, memory=16384 KiB, threads=1, keyLen=32.
func deriveAuthKey(address, password string) string {
	saltHash := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(address))))
	key := argon2.IDKey([]byte(password), saltHash[:], 3, 16384, 1, 32)
	return hex.EncodeToString(key)
}

func shortID(id string, n int) string {
	if len(id) <= n {
		return id
	}
	return id[:n]
}

func confirmAction(prompt string, yes bool) bool {
	if yes {
		return true
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false
	}
	fmt.Fprintf(os.Stderr, "%s [y/N]: ", prompt)
	var answer string
	fmt.Fscanln(os.Stdin, &answer)
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

func activeToken() string {
	if flagToken != "" {
		return flagToken
	}
	return cfg.ActiveToken()
}

// ---------------------------------------------------------------------------
// Polling infrastructure
// ---------------------------------------------------------------------------

// pollMessage represents a message discovered by the poller.
type pollMessage struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Subject string `json:"subject"`
	Address string `json:"address"`
}

const (
	pollInterval       = 2 * time.Second
	maxConsecutiveFail = 5
)

// pollerTarget is an immutable snapshot of everything the poller needs.
// Constructed once by the caller (under lock if needed), then passed by value.
type pollerTarget struct {
	accountPath string
	client      *client.Client
}

// pollerTargetFromConfig builds a pollerTarget from the current global config.
// Safe for single-threaded CLI commands (wait, watch). NOT safe under MCP
// concurrency — use mcpPollerTarget() instead.
func pollerTargetFromConfig() (pollerTarget, error) {
	ap, err := accountPath()
	if err != nil {
		return pollerTarget{}, err
	}
	return pollerTarget{
		accountPath: ap,
		client:      newClient(),
	}, nil
}

// startPoller begins polling for new messages.
// It returns immediately with two channels:
//   - msgCh delivers new messages oldest-first.
//   - errCh delivers at most one error, then the poller exits.
//
// The poller respects ctx cancellation and never closes either channel.
func startPoller(ctx context.Context, target pollerTarget) (<-chan pollMessage, <-chan error) {
	msgCh := make(chan pollMessage, 16)
	errCh := make(chan error, 1)

	go func() {
		if err := runPoller(ctx, target, msgCh); err != nil {
			select {
			case errCh <- err:
			case <-ctx.Done():
			}
		}
	}()

	return msgCh, errCh
}

// runPoller is the synchronous core of the poller. It blocks until the context
// is cancelled or a fatal/threshold error occurs. It never reads global state.
func runPoller(ctx context.Context, target pollerTarget, msgCh chan<- pollMessage) error {
	// Build baseline: scan all pages so we never report pre-existing messages.
	seen, err := buildBaseline(ctx, target.client, target.accountPath)
	if err != nil {
		return fmt.Errorf("building baseline: %w", err)
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	consecutiveFails := 0

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			newMsgs, err := scanNewMessages(ctx, target.client, target.accountPath, seen)
			if err != nil {
				// Context cancellation is normal shutdown, not a failure.
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
					return nil
				}
				if isFatalAPIError(err) {
					return err
				}
				consecutiveFails++
				if consecutiveFails >= maxConsecutiveFail {
					return fmt.Errorf("polling failed %d times consecutively, last error: %w", consecutiveFails, err)
				}
				continue
			}
			consecutiveFails = 0
			for _, m := range newMsgs {
				seen[m.ID] = true
				select {
				case msgCh <- m:
				case <-ctx.Done():
					return nil
				}
			}
		}
	}
}

// buildBaseline scans all pages of the inbox to populate the seen set.
func buildBaseline(ctx context.Context, c *client.Client, ap string) (map[string]bool, error) {
	seen := make(map[string]bool)
	for page := 1; ; page++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msgs, err := fetchMessagesPage(ctx, c, ap, page)
		if err != nil {
			return nil, err
		}
		if len(msgs) == 0 {
			break
		}
		for _, m := range msgs {
			seen[m.ID] = true
		}
		// Server returns up to 30 per page; fewer means last page.
		if len(msgs) < 30 {
			break
		}
	}
	return seen, nil
}

// scanNewMessages fetches pages starting from 1, collecting unseen messages,
// and stops when it hits a known ID or an empty page. Returns oldest-first.
func scanNewMessages(ctx context.Context, c *client.Client, ap string, seen map[string]bool) ([]pollMessage, error) {
	var collected []pollMessage
	for page := 1; ; page++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msgs, err := fetchMessagesPage(ctx, c, ap, page)
		if err != nil {
			return nil, err
		}
		if len(msgs) == 0 {
			break
		}
		hitKnown := false
		for _, m := range msgs {
			if seen[m.ID] {
				hitKnown = true
				break
			}
			collected = append(collected, m)
		}
		if hitKnown || len(msgs) < 30 {
			break
		}
	}
	// Reverse so oldest is first.
	for i, j := 0, len(collected)-1; i < j; i, j = i+1, j-1 {
		collected[i], collected[j] = collected[j], collected[i]
	}
	return collected, nil
}

// fetchMessagesPage fetches a single page of messages using a context-aware request.
func fetchMessagesPage(ctx context.Context, c *client.Client, ap string, page int) ([]pollMessage, error) {
	data, err := c.GetContext(ctx, fmt.Sprintf("%s/messages?page=%d", ap, page))
	if err != nil {
		return nil, err
	}
	var resp struct {
		Messages []pollMessage `json:"messages"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parsing messages: %w", err)
	}
	return resp.Messages, nil
}

// isFatalAPIError returns true if the error is an API error that will never
// succeed on retry (auth failure, not found, etc.).
func isFatalAPIError(err error) bool {
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		return apiErr.IsFatal()
	}
	return false
}
