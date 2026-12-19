// Package client shares the HTTP transport and API operations used by CLI and MCP.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type APIError struct {
	Status    int             `json:"status"`
	Code      string          `json:"error"`
	Message   string          `json:"message"`
	RequestID string          `json:"request_id,omitempty"`
	Details   json.RawMessage `json:"details,omitempty"`
}

func (e *APIError) Error() string {
	text := fmt.Sprintf("HTTP %d: %s", e.Status, e.Code)
	if e.Message != "" {
		text += ": " + e.Message
	}
	if e.RequestID != "" {
		text += " (request_id=" + e.RequestID + ")"
	}
	return text
}

func (e *APIError) IsFatal() bool {
	return e.Status >= 400 && e.Status < 500 && e.Status != 429
}

type Client struct {
	base, token string
	TenantID    int64
}

func New(base, token string) *Client { return &Client{base: base, token: token} }

func DomainPath(domain string) string { return "/domains/" + url.PathEscape(domain) }

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Honor a server's longer delay by returning the error to the caller.
func retryDelay(h http.Header, attempt int) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		v = h.Get("RateLimit-Reset")
		if n, err := strconv.ParseInt(v, 10, 32); err == nil && n >= 1_000_000_000 {
			return max(0, time.Until(time.Unix(n, 0)))
		}
	}
	if n, err := strconv.ParseUint(v, 10, 32); err == nil {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t))
	}
	return time.Second << attempt
}

func (c *Client) JSON(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	data, err := c.Request(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, nil
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("expected JSON from %s %s", method, path)
	}
	return data, nil
}

// Request also serves binary attachments, original messages and plain-text views.
func (c *Client) Request(ctx context.Context, method, path string, body any) ([]byte, error) {
	data, _, err := c.request(ctx, method, path, body)
	return data, err
}

func (c *Client) request(ctx context.Context, method, path string, body any) ([]byte, http.Header, error) {
	var reader io.Reader
	contentType := "application/json"
	switch b := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(b)
		contentType = "message/rfc822"
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return nil, nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return nil, nil, err
	}
	if reader != nil {
		req.Header.Set("Content-Type", contentType)
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.TenantID != 0 {
		req.Header.Set("X-Tenant-Id", strconv.FormatInt(c.TenantID, 10))
	}
	q := req.URL.Query()
	httpClient := http.Client{Timeout: 30 * time.Second}
	// Private inboxes can long-poll for up to 60 seconds.
	if q.Has("wait") {
		httpClient.Timeout = 70 * time.Second
	}
	// A private read with ?delete is a write. Never replay it.
	canRetry := method == http.MethodGet && !q.Has("delete")
	for attempt := 0; ; attempt++ {
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, nil, err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, nil, err
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return data, resp.Header, nil
		}
		if canRetry && attempt < 3 && (resp.StatusCode == 429 || resp.StatusCode == 503) {
			if delay := retryDelay(resp.Header, attempt); delay <= 30*time.Second {
				if err := sleepContext(ctx, delay); err != nil {
					return nil, nil, err
				}
				continue
			}
		}
		var api APIError
		if err := json.Unmarshal(data, &api); err != nil || api.Code == "" {
			api.Code = http.StatusText(resp.StatusCode)
		}
		api.Status = resp.StatusCode
		if api.RequestID == "" {
			api.RequestID = resp.Header.Get("X-Request-Id")
		}
		return nil, nil, &api
	}
}
