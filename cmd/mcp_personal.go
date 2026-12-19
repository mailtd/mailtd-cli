package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type workspaceInput struct {
	Workspace string `json:"workspace,omitempty" jsonschema:"Select the workspace credential for this request."`
}

func registerPersonalTools(s *mcp.Server) {
	type createInput struct {
		Address  string `json:"address" jsonschema:"Full mailbox address on a system domain from list_domains."`
		Password string `json:"password"`
	}
	type listInput struct {
		Cursor string `json:"cursor,omitempty" jsonschema:"Pass next_cursor from a previous page. Omit when searching."`
		Query  string `json:"q,omitempty" jsonschema:"Search by email address instead of paging."`
	}
	type accountInput struct {
		AccountID string `json:"account_id"`
	}
	type pageInput struct {
		accountInput
		Page int `json:"page,omitempty"`
	}
	type messageInput struct {
		AccountID string `json:"account_id,omitempty"`
		MessageID string `json:"message_id,omitempty"`
		ID        string `json:"id,omitempty" jsonschema:"Saved mailbox only. Supply alone."`
	}
	type attachmentInput struct {
		accountInput
		MessageID string `json:"message_id"`
	}
	type waitInput struct {
		AccountID string   `json:"account_id,omitempty"`
		Timeout   *float64 `json:"timeout_seconds,omitempty" jsonschema:"Maximum wait in seconds (default 30)."`
		Subject   string   `json:"subject,omitempty" jsonschema:"Case-insensitive subject substring."`
		From      string   `json:"from,omitempty" jsonschema:"Case-insensitive sender substring."`
	}
	for _, name := range []string{"list_domains", "list_available_domains"} {
		addMCPTool(s, name, "List every allowed system domain and your verified custom domains for personal mailboxes.", func(ctx context.Context, _ map[string]any, _ emptyInput) (any, error) {
			domains, err := mcpOptionalClient().ListAvailableDomains(ctx)
			return client.SystemDomainsResponse{Domains: domains}, err
		})
	}
	addAPITool(s, "create_mailbox", "Create a personal mailbox with an address and password.", func(ctx context.Context, c mcpAPI, in createInput) (any, error) {
		return c.CreateAccount(ctx, in.Address, in.Password)
	})
	addAPITool(s, "list_mailboxes", "List or search owned mailboxes, up to 30 per call. Use list_accounts for locally saved mailboxes.", func(ctx context.Context, c mcpAPI, in listInput) (any, error) {
		if in.Cursor != "" && in.Query != "" {
			return nil, fmt.Errorf("supply either cursor or q, not both")
		}
		path := "/user/accounts"
		if in.Cursor != "" {
			path += "?cursor=" + url.QueryEscape(in.Cursor)
		} else if in.Query != "" {
			path += "?q=" + url.QueryEscape(in.Query)
		}
		return c.JSON(ctx, "GET", path, nil)
	})
	addAPITool(s, "list_messages", "List messages in a personal mailbox.", func(ctx context.Context, c mcpAPI, in pageInput) (any, error) {
		return c.ListAccountMessages(ctx, in.AccountID, in.Page)
	})
	addAPITool(s, "read_message", "Read one message by account_id and message_id, or use id alone for the active mailbox.", func(ctx context.Context, c mcpAPI, in messageInput) (any, error) {
		return c.GetAccountMessage(ctx, in.AccountID, in.MessageID)
	})
	addMCPTool(s, "wait_for_email", "With account_id, find a matching message including existing mail. Otherwise wait for a new delivery to the active mailbox. Default timeout is 30 seconds.", func(ctx context.Context, args map[string]any, in waitInput) (any, error) {
		opts := client.AccountWaitOptions{Subject: in.Subject, Sender: in.From, Timeout: client.DefaultAccountWait}
		if in.Timeout != nil {
			opts.Timeout = time.Duration(*in.Timeout * float64(time.Second))
			if opts.Timeout <= 0 {
				return nil, fmt.Errorf("invalid timeout_seconds")
			}
		}
		if in.AccountID == "" {
			if in.Subject != "" || in.From != "" {
				return nil, fmt.Errorf("subject and from require account_id")
			}
			return legacyWait(ctx, opts.Timeout)
		}
		c, err := mcpAPIFor("wait_for_email", args)
		if err != nil {
			return nil, err
		}
		msg, err := c.WaitForAccountEmail(ctx, in.AccountID, opts)
		return map[string]any{"found": msg != nil, "message": msg}, err
	})
	addAPITool(s, "delete_message", "Delete one message by account_id and message_id, or use id alone for the active mailbox.", func(ctx context.Context, c mcpAPI, in messageInput) (any, error) {
		err := c.DeleteAccountMessage(ctx, in.AccountID, in.MessageID)
		return map[string]any{"deleted": true, "account_id": in.AccountID, "message_id": in.MessageID}, err
	})
	addAPITool(s, "delete_mailbox", "Permanently delete one personal mailbox and all its messages.", func(ctx context.Context, c mcpAPI, in accountInput) (any, error) {
		err := c.DeleteAccount(ctx, in.AccountID)
		return map[string]any{"deleted": true, "account_id": in.AccountID}, err
	})
	addAPITool(s, "list_attachments", "List attachment metadata on one personal mailbox message.", func(ctx context.Context, c mcpAPI, in attachmentInput) (any, error) {
		msg, err := c.GetAccountMessage(ctx, in.AccountID, in.MessageID)
		if err != nil {
			return nil, err
		}
		var detail struct{ Attachments []json.RawMessage }
		if err := json.Unmarshal(msg, &detail); err != nil {
			return nil, err
		}
		if detail.Attachments == nil {
			detail.Attachments = []json.RawMessage{}
		}
		return map[string]any{"message_id": in.MessageID, "attachments": detail.Attachments}, nil
	})
	addAPITool(s, "list_webhooks", "List outbound webhooks. Defaults to the personal workspace.", func(ctx context.Context, c mcpAPI, _ workspaceInput) (any, error) {
		return c.ListWebhooks(ctx)
	})
	addAPITool(s, "account_status", "Get the authenticated user profile and status.", func(ctx context.Context, c mcpAPI, _ emptyInput) (any, error) {
		return c.JSON(ctx, "GET", "/user/me", nil)
	})
}
