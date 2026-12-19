package client

import (
	"cmp"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/url"
	"strconv"
)

const DefaultInboxWait = "30s"

type InboxQuery struct {
	Limit                   int
	Skip                    *int
	Cursor, Sort, Tag, Wait string
	Full, DecodeSubject     *bool
}

func inboxPath(domain, inbox string) string {
	path := DomainPath(domain) + "/inboxes/"
	if inbox == "*" {
		return path + "*"
	}
	return path + url.PathEscape(inbox)
}

func (c *Client) ListPrivateMessages(ctx context.Context, domain, inbox string, opts InboxQuery) (json.RawMessage, error) {
	if inbox == "" {
		inbox = "*"
	}
	path := inboxPath(domain, inbox)
	q := url.Values{}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Skip != nil {
		q.Set("skip", strconv.Itoa(*opts.Skip))
	}
	if opts.Full != nil {
		q.Set("full", strconv.FormatBool(*opts.Full))
	}
	if opts.DecodeSubject != nil {
		q.Set("decode_subject", strconv.FormatBool(*opts.DecodeSubject))
	}
	if opts.Cursor != "" {
		q.Set("cursor", opts.Cursor)
	}
	if opts.Sort != "" {
		q.Set("sort", opts.Sort)
	}
	if opts.Tag != "" {
		q.Set("tag", opts.Tag)
	}
	if opts.Wait != "" {
		q.Set("wait", opts.Wait)
	}
	if len(q) != 0 {
		path += "?" + q.Encode()
	}
	return c.JSON(ctx, http.MethodGet, path, nil)
}

func privateMessagePath(domain, inbox, id string) string {
	suffix := "/messages/" + url.PathEscape(id)
	if inbox == "" {
		return DomainPath(domain) + suffix
	}
	return inboxPath(domain, inbox) + suffix
}

// ReadPrivateMessage leaves raw and text parts as bytes. All other parts
// carry JSON, including fields added by the server after this CLI release.
func (c *Client) ReadPrivateMessage(ctx context.Context, domain, inbox, id, part, delay string) (any, error) {
	path := privateMessagePath(domain, inbox, id)
	if part != "" {
		path += "/" + url.PathEscape(part)
	} else if delay != "" {
		path += "?delete=" + url.QueryEscape(delay)
	}
	switch part {
	case "raw", "text", "textplain", "texthtml":
		return c.Request(ctx, http.MethodGet, path, nil)
	default:
		return c.JSON(ctx, http.MethodGet, path, nil)
	}
}

func (c *Client) InjectPrivateMessage(ctx context.Context, domain, inbox string, body any) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodPost, inboxPath(domain, inbox), body)
}

func (c *Client) DownloadPrivateAttachment(ctx context.Context, domain, inbox, id, attachment string) ([]byte, string, string, error) {
	path := privateMessagePath(domain, inbox, id) + "/attachments/" + url.PathEscape(attachment)
	data, headers, err := c.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, "", "", err
	}
	// Missing or malformed disposition leaves the suggested name unset.
	_, params, _ := mime.ParseMediaType(headers.Get("Content-Disposition"))
	return data, params["filename"], cmp.Or(headers.Get("Content-Type"), "application/octet-stream"), nil
}

func (c *Client) DeletePrivateMessage(ctx context.Context, domain, inbox, id string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodDelete, privateMessagePath(domain, inbox, id), nil)
}

func (c *Client) ClearPrivateInbox(ctx context.Context, domain, inbox string) (json.RawMessage, error) {
	if inbox == "*" {
		return c.JSON(ctx, http.MethodDelete, DomainPath(domain)+"/inboxes", nil)
	}
	return c.JSON(ctx, http.MethodDelete, inboxPath(domain, inbox), nil)
}
