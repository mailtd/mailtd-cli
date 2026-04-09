package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// cfgMu protects the global cfg during concurrent MCP tool calls.
var cfgMu sync.RWMutex

// mcpPollerTarget builds a pollerTarget under cfgMu read lock, ensuring
// accountPath and client come from the same config snapshot.
func mcpPollerTarget() (pollerTarget, error) {
	cfgMu.RLock()
	defer cfgMu.RUnlock()

	ap, err := accountPath()
	if err != nil {
		return pollerTarget{}, err
	}
	return pollerTarget{
		accountPath: ap,
		client:      newClient(),
	}, nil
}

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "mcp",
		Short: "Run as MCP server (stdio) for AI tools",
		RunE: func(cmd *cobra.Command, args []string) error {
			s := mcp.NewServer(&mcp.Implementation{
				Name:    "mailtd",
				Version: Version,
			}, nil)
			registerTools(s)
			return s.Run(context.Background(), &mcp.StdioTransport{})
		},
	})
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func errResult(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}, IsError: true}
}

// cfgAtomicSave snapshots cfg, runs mutate, saves to disk.
// On save failure, restores the snapshot so in-memory state stays clean.
// Caller must NOT hold cfgMu — this acquires a write lock internally.
func cfgAtomicSave(mutate func()) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()
	snap := cfg.Snapshot()
	mutate()
	if err := cfg.Save(); err != nil {
		cfg.Restore(snap)
		return err
	}
	return nil
}

func saveToken(data []byte, address string) error {
	var resp struct {
		ID      string `json:"id"`
		Address string `json:"address"`
		Token   string `json:"token"`
	}
	if json.Unmarshal(data, &resp) == nil && resp.Token != "" {
		addr := resp.Address
		if addr == "" {
			addr = address
		}
		return cfgAtomicSave(func() {
			cfg.SetMailbox(addr, resp.Token, resp.ID)
		})
	}
	return nil
}

// mcpAccountPath returns the account-scoped API prefix for MCP calls.
func mcpAccountPath() (string, error) {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return accountPath()
}

type emptyInput struct{}

type msgInput struct {
	ID string `json:"id" jsonschema:"message ID"`
}

type addrInput struct {
	Address string `json:"address" jsonschema:"email address"`
}

type credInput struct {
	Address  string `json:"address" jsonschema:"full email address, e.g. user@mail.td"`
	Password string `json:"password" jsonschema:"password for the mailbox"`
}

// mcpClient returns a Client with cfg read-locked for the duration of the read.
func mcpClient() *client.Client {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return newClient()
}

// mcpResolveCreateAuth returns the token with cfg read-locked.
func mcpResolveCreateAuth() (string, error) {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return resolveCreateAuth()
}

// mcpActiveToken returns the active token with cfg read-locked.
func mcpActiveToken() string {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return activeToken()
}

func registerTools(s *mcp.Server) {
	destructive := &mcp.ToolAnnotations{DestructiveHint: ptr(true)}

	// ── list_domains ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_domains",
		Description: "List available email domains",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		data, err := mcpClient().Get("/api/domains")
		if err != nil {
			return errResult(err), nil, nil
		}
		return textResult(string(data)), nil, nil
	})

	// ── create_account ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_account",
		Description: "Create a new email address with a specific address and password",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in credInput) (*mcp.CallToolResult, any, error) {
		token, err := mcpResolveCreateAuth()
		if err != nil {
			return errResult(err), nil, nil
		}
		c := newCreateClientWith(token)
		authKey := deriveAuthKey(in.Address, in.Password)
		body := map[string]any{"address": in.Address, "auth_key": authKey}

		data, err := c.Post("/api/accounts", body)
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := saveToken(data, ""); err != nil {
			return errResult(err), nil, nil
		}
		return textResult(string(data)), nil, nil
	})

	// ── quick_account ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "quick_account",
		Description: "Create a random email address instantly, returns address and password",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		token, err := mcpResolveCreateAuth()
		if err != nil {
			return errResult(err), nil, nil
		}
		c := newCreateClientWith(token)
		data, err := c.Get("/api/domains")
		if err != nil {
			return errResult(err), nil, nil
		}
		var domResp struct {
			Domains []struct {
				Domain  string `json:"domain"`
				Default bool   `json:"default"`
			} `json:"domains"`
		}
		if err := json.Unmarshal(data, &domResp); err != nil || len(domResp.Domains) == 0 {
			return errResult(fmt.Errorf("no domains available")), nil, nil
		}
		domain := domResp.Domains[0].Domain
		for _, d := range domResp.Domains {
			if d.Default {
				domain = d.Domain
				break
			}
		}

		local, err := randomString(10)
		if err != nil {
			return errResult(err), nil, nil
		}
		password, err := randomString(8)
		if err != nil {
			return errResult(err), nil, nil
		}
		address := local + "@" + domain

		authKey := deriveAuthKey(address, password)
		body := map[string]any{"address": address, "auth_key": authKey}

		data, err = c.Post("/api/accounts", body)
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := saveToken(data, ""); err != nil {
			return errResult(err), nil, nil
		}

		result := map[string]any{"password": password}
		if err := json.Unmarshal(data, &result); err != nil {
			return errResult(fmt.Errorf("parsing response: %w", err)), nil, nil
		}
		out, _ := json.Marshal(result)
		return textResult(string(out)), nil, nil
	})

	// ── whoami ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "whoami",
		Description: "Show current mailbox info (address, quota, usage)",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		ap, err := mcpAccountPath()
		if err != nil {
			return errResult(err), nil, nil
		}
		data, err := mcpClient().Get(ap)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textResult(string(data)), nil, nil
	})

	// ── inbox ──
	type inboxInput struct {
		Page int `json:"page,omitempty" jsonschema:"page number, default 1"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "inbox",
		Description: "List messages in the current mailbox",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in inboxInput) (*mcp.CallToolResult, any, error) {
		ap, err := mcpAccountPath()
		if err != nil {
			return errResult(err), nil, nil
		}
		page := max(in.Page, 1)
		data, err := mcpClient().Get(fmt.Sprintf("%s/messages?page=%d", ap, page))
		if err != nil {
			return errResult(err), nil, nil
		}
		return textResult(string(data)), nil, nil
	})

	// ── read_message ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "read_message",
		Description: "Read a specific email message by ID (returns from, subject, body, attachments)",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in msgInput) (*mcp.CallToolResult, any, error) {
		ap, err := mcpAccountPath()
		if err != nil {
			return errResult(err), nil, nil
		}
		data, err := mcpClient().Get(ap + "/messages/" + in.ID)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textResult(string(data)), nil, nil
	})

	// ── delete_message ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_message",
		Description: "Delete a specific email message by ID",
		Annotations: destructive,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in msgInput) (*mcp.CallToolResult, any, error) {
		ap, err := mcpAccountPath()
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := mcpClient().Delete(ap + "/messages/" + in.ID); err != nil {
			return errResult(err), nil, nil
		}
		return textResult("Message deleted."), nil, nil
	})

	// ── delete_account ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_account",
		Description: "Delete the current mailbox and all its messages (destructive, irreversible)",
		Annotations: destructive,
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		tokenOverride := flagToken != "" || os.Getenv("MAILTD_TOKEN") != ""

		cfgMu.RLock()
		addr := cfg.ActiveMailbox
		cfgMu.RUnlock()

		if !tokenOverride && addr == "" {
			return errResult(fmt.Errorf("no active mailbox")), nil, nil
		}
		ap, err := mcpAccountPath()
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := mcpClient().Delete(ap); err != nil {
			return errResult(err), nil, nil
		}
		// Only update local config when deleting the saved active mailbox.
		if !tokenOverride && addr != "" {
			if err := cfgAtomicSave(func() { cfg.RemoveMailbox(addr) }); err != nil {
				return errResult(err), nil, nil
			}
			return textResult("Deleted: " + addr), nil, nil
		}
		return textResult("Account deleted."), nil, nil
	})

	// ── wait_for_email ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "wait_for_email",
		Description: "Wait for the next email to arrive (blocks until received)",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		target, err := mcpPollerTarget()
		if err != nil {
			return errResult(err), nil, nil
		}
		msgCh, errCh := startPoller(ctx, target)

		select {
		case msg := <-msgCh:
			data, _ := json.Marshal(msg)
			return textResult(string(data)), nil, nil
		case err := <-errCh:
			return errResult(err), nil, nil
		case <-ctx.Done():
			return errResult(ctx.Err()), nil, nil
		}
	})

	// ── list_accounts ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_accounts",
		Description: "List all locally saved mailbox accounts and which is active",
	}, func(ctx context.Context, req *mcp.CallToolRequest, _ emptyInput) (*mcp.CallToolResult, any, error) {
		type acct struct {
			Address string `json:"address"`
			Active  bool   `json:"active"`
		}
		cfgMu.RLock()
		list := make([]acct, 0, len(cfg.Mailboxes))
		for addr := range cfg.Mailboxes {
			list = append(list, acct{addr, addr == cfg.ActiveMailbox})
		}
		cfgMu.RUnlock()
		out, _ := json.Marshal(map[string]any{"accounts": list})
		return textResult(string(out)), nil, nil
	})

	// ── switch_account ──
	mcp.AddTool(s, &mcp.Tool{
		Name:        "switch_account",
		Description: "Switch the active mailbox to a different saved account",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in addrInput) (*mcp.CallToolResult, any, error) {
		cfgMu.RLock()
		_, ok := cfg.Mailboxes[in.Address]
		cfgMu.RUnlock()
		if !ok {
			return errResult(fmt.Errorf("account %s not found", in.Address)), nil, nil
		}
		if err := cfgAtomicSave(func() { cfg.ActiveMailbox = in.Address }); err != nil {
			return errResult(err), nil, nil
		}
		return textResult("Switched to " + in.Address), nil, nil
	})
}

func ptr[T any](v T) *T { return &v }
