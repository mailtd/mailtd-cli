package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"
)

var ErrTimeout = errors.New("request timed out")

// APIError carries the HTTP status code and server error code so callers can
// distinguish fatal errors (auth, not-found) from transient ones (5xx, timeout).
type APIError struct {
	Status  int    // HTTP status code
	Code    string // server error code, e.g. "invalid_token"
	Message string // human-readable detail (may be empty)
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("server returned %d", e.Status)
}

// IsFatal returns true for errors that will never succeed on retry:
// authentication failures, missing resources, and client errors (4xx excl. 429).
func (e *APIError) IsFatal() bool {
	switch e.Status {
	case 401, 403, 404, 422:
		return true
	}
	return e.Status >= 400 && e.Status < 500 && e.Status != 429
}

const maxRetries = 3

type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func New(base, token string) *Client {
	return &Client{
		Base:  base,
		Token: token,
		HTTP:  &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *Client) do(method, path string, body any) ([]byte, int, error) {
	var bodyBytes []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		bodyBytes = b
	}

	for attempt := 0; ; attempt++ {
		var r io.Reader
		if bodyBytes != nil {
			r = bytes.NewReader(bodyBytes)
		}

		req, err := http.NewRequest(method, c.Base+path, r)
		if err != nil {
			return nil, 0, err
		}
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			if isTimeout(err) {
				return nil, 0, fmt.Errorf("%w: %v", ErrTimeout, err)
			}
			return nil, 0, err
		}

		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, resp.StatusCode, err
		}

		if resp.StatusCode == 429 && attempt < maxRetries {
			wait := time.Duration(1<<uint(attempt)) * time.Second // 1s, 2s, 4s
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if seconds, err := strconv.Atoi(ra); err == nil {
					wait = time.Duration(seconds) * time.Second
				} else if t, err := http.ParseTime(ra); err == nil {
					if d := time.Until(t); d > 0 {
						wait = d
					}
				}
			}
			time.Sleep(wait)
			continue
		}

		return data, resp.StatusCode, nil
	}
}

func (c *Client) Get(path string) ([]byte, error) {
	data, code, err := c.do("GET", path, nil)
	if err != nil {
		return nil, err
	}
	if code >= 400 {
		return nil, parseError(data, code)
	}
	return data, nil
}

func (c *Client) Post(path string, body any) ([]byte, error) {
	data, code, err := c.do("POST", path, body)
	if err != nil {
		return nil, err
	}
	if code >= 400 {
		return nil, parseError(data, code)
	}
	return data, nil
}

func (c *Client) Put(path string, body any) ([]byte, error) {
	data, code, err := c.do("PUT", path, body)
	if err != nil {
		return nil, err
	}
	if code >= 400 {
		return nil, parseError(data, code)
	}
	return data, nil
}

func (c *Client) Delete(path string) error {
	data, code, err := c.do("DELETE", path, nil)
	if err != nil {
		return err
	}
	if code >= 400 {
		return parseError(data, code)
	}
	return nil
}

func (c *Client) GetRaw(path string) ([]byte, string, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest("GET", c.Base+path, nil)
		if err != nil {
			return nil, "", err
		}
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			if isTimeout(err) {
				return nil, "", fmt.Errorf("%w: %v", ErrTimeout, err)
			}
			return nil, "", err
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, "", err
		}

		if resp.StatusCode == 429 && attempt < maxRetries {
			wait := time.Duration(1<<uint(attempt)) * time.Second
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if seconds, err := strconv.Atoi(ra); err == nil {
					wait = time.Duration(seconds) * time.Second
				} else if t, err := http.ParseTime(ra); err == nil {
					if d := time.Until(t); d > 0 {
						wait = d
					}
				}
			}
			time.Sleep(wait)
			continue
		}

		if resp.StatusCode >= 400 {
			return nil, "", parseError(data, resp.StatusCode)
		}
		ct := resp.Header.Get("Content-Type")
		return data, ct, nil
	}
}

// ---------------------------------------------------------------------------
// Context-aware variants (used by long-lived pollers that must respect cancel)
// ---------------------------------------------------------------------------

// sleepContext blocks for d or until ctx is cancelled.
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

func (c *Client) doCtx(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	var bodyBytes []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		bodyBytes = b
	}

	for attempt := 0; ; attempt++ {
		var r io.Reader
		if bodyBytes != nil {
			r = bytes.NewReader(bodyBytes)
		}

		req, err := http.NewRequestWithContext(ctx, method, c.Base+path, r)
		if err != nil {
			return nil, 0, err
		}
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if c.Token != "" {
			req.Header.Set("Authorization", "Bearer "+c.Token)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, 0, ctx.Err()
			}
			if isTimeout(err) {
				return nil, 0, fmt.Errorf("%w: %v", ErrTimeout, err)
			}
			return nil, 0, err
		}

		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, resp.StatusCode, err
		}

		if resp.StatusCode == 429 && attempt < maxRetries {
			wait := time.Duration(1<<uint(attempt)) * time.Second
			if ra := resp.Header.Get("Retry-After"); ra != "" {
				if seconds, err := strconv.Atoi(ra); err == nil {
					wait = time.Duration(seconds) * time.Second
				} else if t, err := http.ParseTime(ra); err == nil {
					if d := time.Until(t); d > 0 {
						wait = d
					}
				}
			}
			if err := sleepContext(ctx, wait); err != nil {
				return nil, 0, err
			}
			continue
		}

		return data, resp.StatusCode, nil
	}
}

// GetContext is like Get but respects context cancellation.
func (c *Client) GetContext(ctx context.Context, path string) ([]byte, error) {
	data, code, err := c.doCtx(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	if code >= 400 {
		return nil, parseError(data, code)
	}
	return data, nil
}

// GetRawContext is like GetRaw but respects context cancellation.
func (c *Client) GetRawContext(ctx context.Context, path string) ([]byte, string, error) {
	data, code, err := c.doCtx(ctx, "GET", path, nil)
	if err != nil {
		return nil, "", err
	}
	if code >= 400 {
		return nil, "", parseError(data, code)
	}
	// We don't have the Content-Type header from doCtx; use Get for raw needs.
	// For polling this is sufficient — callers needing Content-Type should use GetRaw.
	return data, "", nil
}

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func parseError(data []byte, code int) *APIError {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	json.Unmarshal(data, &e)
	return &APIError{
		Status:  code,
		Code:    e.Error,
		Message: e.Message,
	}
}
