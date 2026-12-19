package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type MailboxDomain struct {
	ID        string `json:"id,omitempty"`
	Domain    string `json:"domain"`
	Default   bool   `json:"default,omitempty"`
	ProOnly   bool   `json:"pro_only,omitempty"`
	SortOrder int    `json:"sort_order,omitempty"`
	Custom    bool   `json:"custom,omitempty"`
}

type SystemDomainsResponse struct {
	Domains []MailboxDomain `json:"domains"`
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	raw, err := c.Request(ctx, "GET", path, nil)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// Only expose verified domains from the active user's own account, without DNS secrets.
func (c *Client) ListAvailableDomains(ctx context.Context) ([]MailboxDomain, error) {
	var result SystemDomainsResponse
	if err := c.get(ctx, "/system-domains", &result); err != nil {
		return nil, err
	}
	if result.Domains == nil {
		return nil, errors.New("missing system domains")
	}
	seen := make(map[string]bool, len(result.Domains))
	for _, d := range result.Domains {
		if d.Domain == "" {
			return nil, errors.New("missing system domain name")
		}
		seen[strings.ToLower(d.Domain)] = true
	}
	if !strings.HasPrefix(c.token, "td_") && !strings.HasPrefix(c.token, "tm_pro_") {
		return result.Domains, nil
	}
	var user struct {
		Status     string
		Downgraded *bool
	}
	if err := c.get(ctx, "/user/me", &user); err != nil {
		return nil, err
	}
	if user.Status != "active" || user.Downgraded == nil || *user.Downgraded {
		return result.Domains, nil
	}
	var own struct {
		Domains []struct {
			ID, Domain   string
			VerifyStatus string `json:"verify_status"`
		}
	}
	if err := c.get(ctx, "/user/domains", &own); err != nil {
		return nil, err
	}
	for _, d := range own.Domains {
		key := strings.ToLower(d.Domain)
		if key != "" && d.VerifyStatus == "verified" && !seen[key] {
			result.Domains = append(result.Domains, MailboxDomain{ID: d.ID, Domain: d.Domain, Custom: true})
			seen[key] = true
		}
	}
	return result.Domains, nil
}

func (c *Client) ListHistoryMailboxes(ctx context.Context, size int, cursor, query string) (json.RawMessage, error) {
	q := url.Values{}
	if size > 0 {
		q.Set("page_size", strconv.Itoa(size))
	}
	if cursor != "" {
		q.Set("cursor", cursor)
	}
	if query != "" {
		q.Set("q", query)
	}
	path := "/history/mailboxes"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return c.JSON(ctx, "GET", path, nil)
}

func (c *Client) CreateAccount(ctx context.Context, address, password string) (json.RawMessage, error) {
	return c.JSON(ctx, "POST", "/accounts", map[string]string{"address": address, "password": password})
}

func accountPath(id string) string { return "/accounts/" + url.PathEscape(id) }

func accountMessagePath(id, message string) string {
	return accountPath(id) + "/messages/" + url.PathEscape(message)
}

func (c *Client) GetAccount(ctx context.Context, id string) (json.RawMessage, error) {
	return c.JSON(ctx, "GET", accountPath(id), nil)
}

func (c *Client) DeleteAccount(ctx context.Context, id string) error {
	_, err := c.Request(ctx, "DELETE", accountPath(id), nil)
	return err
}

func (c *Client) GetAccountMessage(ctx context.Context, id, message string) (json.RawMessage, error) {
	return c.JSON(ctx, "GET", accountMessagePath(id, message), nil)
}

func (c *Client) DeleteAccountMessage(ctx context.Context, id, message string) error {
	_, err := c.Request(ctx, "DELETE", accountMessagePath(id, message), nil)
	return err
}

func (c *Client) ListAccountMessages(ctx context.Context, id string, page int) (json.RawMessage, error) {
	path := accountPath(id) + "/messages"
	if page > 0 {
		path += "?page=" + strconv.Itoa(page)
	}
	return c.JSON(ctx, "GET", path, nil)
}

const DefaultAccountWait = 30 * time.Second

type AccountWaitOptions struct {
	Subject, Sender string
	Timeout         time.Duration
}

// Personal waits include existing messages. Saved mailbox waits only report new arrivals.
func (c *Client) WaitForAccountEmail(ctx context.Context, id string, opts AccountWaitOptions) (json.RawMessage, error) {
	if opts.Timeout == 0 {
		opts.Timeout = DefaultAccountWait
	}
	wait, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	subject, sender := strings.ToLower(opts.Subject), strings.ToLower(opts.Sender)
	for {
		raw, err := c.ListAccountMessages(wait, id, 1)
		if err == nil {
			var page struct{ Messages []json.RawMessage }
			if err := json.Unmarshal(raw, &page); err != nil {
				return nil, err
			}
			for _, m := range page.Messages {
				var fields struct{ Subject, Sender, From string }
				if err := json.Unmarshal(m, &fields); err != nil {
					return nil, err
				}
				if fields.From != "" {
					fields.Sender = fields.From
				}
				if strings.Contains(strings.ToLower(fields.Subject), subject) && strings.Contains(strings.ToLower(fields.Sender), sender) {
					return m, nil
				}
			}
			err = sleepContext(wait, 1500*time.Millisecond)
		}
		if err != nil {
			if wait.Err() == context.DeadlineExceeded && errors.Is(err, context.DeadlineExceeded) {
				return nil, ctx.Err()
			}
			return nil, err
		}
	}
}
