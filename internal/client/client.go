package client

import (
	"bytes"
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

func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

func parseError(data []byte, code int) error {
	var e struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != "" {
		if e.Message != "" {
			return fmt.Errorf("%s: %s", e.Error, e.Message)
		}
		return fmt.Errorf("%s", e.Error)
	}
	return fmt.Errorf("server returned %d", code)
}
