package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/mailtd/mailtd-cli/internal/client"
)

// pollMessage represents a message discovered by the poller.
type pollMessage struct {
	ID      string `json:"id"`
	From    string `json:"from"`
	Subject string `json:"subject"`
	Address string `json:"address"`
}

const (
	pollPageSize       = 30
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
		client:      activeMailboxClient(),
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
			errCh <- err
		}
	}()

	return msgCh, errCh
}

func runPoller(ctx context.Context, target pollerTarget, msgCh chan<- pollMessage) error {
	var cursor pollCursor
	if _, err := cursor.scan(ctx, target); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("building baseline: %w", err)
	}

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
		messages, err := cursor.scan(ctx, target)
		if err != nil {
			// A request timeout is transient unless the caller itself stopped.
			if ctx.Err() != nil {
				return nil
			}
			var apiErr *client.APIError
			if errors.As(err, &apiErr) && apiErr.IsFatal() {
				return err
			}
			failures++
			if failures >= maxConsecutiveFail {
				return fmt.Errorf("polling failed %d times consecutively, last error: %w", failures, err)
			}
			continue
		}
		failures = 0
		for _, m := range messages {
			select {
			case msgCh <- m:
			case <-ctx.Done():
				return nil
			}
		}
	}
}

// The mailbox SQL orders by created_at DESC without an ID tie-breaker.
// Only the latest second and its IDs survive between complete scans.
type pollCursor struct {
	latest time.Time
	ids    map[string]struct{} // nil until the first successful scan, even for an empty mailbox
}

// Keep server-only fields out of watch, wait and MCP output.
type pollRow struct {
	pollMessage
	Sender    string    `json:"sender"`
	CreatedAt time.Time `json:"created_at"`
}

func (t pollerTarget) page(ctx context.Context, page int) ([]pollRow, error) {
	path := fmt.Sprintf("%s/messages?page=%d", t.accountPath, page)
	data, err := t.client.Request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Messages []pollRow `json:"messages"`
		Page     int       `json:"page"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parsing messages page %d: %w", page, err)
	}
	if resp.Messages == nil || len(resp.Messages) > pollPageSize {
		return nil, fmt.Errorf("invalid messages page %d", page)
	}
	if page > 1 && resp.Page != 0 && resp.Page != page {
		return nil, fmt.Errorf("requested messages page %d, got %d", page, resp.Page)
	}
	return resp.Messages, nil
}

func (cursor *pollCursor) scan(ctx context.Context, target pollerTarget) ([]pollMessage, error) {
	baseline := cursor.ids == nil
	cutoff := cursor.latest
	var newest time.Time
	// Offset pages can overlap when mail arrives during a scan. Stage IDs
	// separately so an error on a later page cannot suppress a delivery.
	latestIDs := make(map[string]struct{})
	var otherIDs map[string]struct{}
	var batch []pollMessage
pages:
	for page := 1; ; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, err := target.page(ctx, page)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if strings.TrimSpace(row.ID) == "" || row.CreatedAt.IsZero() {
				return nil, fmt.Errorf("missing message id or created_at on page %d", page)
			}
			at := row.CreatedAt.Truncate(time.Second)
			if newest.IsZero() {
				newest = at
				if baseline {
					cutoff = newest
				}
			}
			if at.Before(cutoff) {
				break pages
			}
			if at.After(newest) {
				// The offset shifted by at least a page. Start over on the
				// next tick instead of emitting a partial, out-of-order batch.
				return nil, fmt.Errorf("messages page %d is newer than the first page", page)
			}
			if _, known := cursor.ids[row.ID]; known {
				continue
			}
			ids := latestIDs
			if !at.Equal(newest) {
				if otherIDs == nil {
					otherIDs = make(map[string]struct{})
				}
				ids = otherIDs
			}
			if _, duplicate := ids[row.ID]; duplicate {
				continue
			}
			ids[row.ID] = struct{}{}
			if baseline {
				continue
			}
			msg := row.pollMessage
			if msg.From == "" {
				msg.From = row.Sender
			}
			batch = append(batch, msg)
		}
		if len(rows) < pollPageSize {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Deletions and expiry must never move the boundary backwards.
	if baseline || newest.After(cursor.latest) {
		cursor.latest, cursor.ids = newest, latestIDs
	} else if newest.Equal(cursor.latest) {
		maps.Copy(cursor.ids, latestIDs)
	}
	slices.Reverse(batch)
	return batch, nil
}
