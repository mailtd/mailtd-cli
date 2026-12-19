package cmd

import (
	"context"
	"fmt"
	"net/url"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/mailtd/mailtd-cli/internal/config"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// mcpPollerTarget builds a pollerTarget under cfgMu read lock, ensuring
// accountPath and client come from the same config snapshot.
func mcpPollerTarget() (pollerTarget, error) {
	cfgMu.RLock()
	defer cfgMu.RUnlock()

	return pollerTargetFromConfig()
}

// The original Go tools use the active mailbox, including its saved JWT.
// Never combine a path from one snapshot with credentials from another.
func legacyMessage(ctx context.Context, id string, remove bool) (any, error) {
	target, err := mcpPollerTarget()
	if err != nil {
		return nil, err
	}
	path := target.accountPath + "/messages/" + url.PathEscape(id)
	if remove {
		_, err := target.client.Request(ctx, "DELETE", path, nil)
		return "Message deleted.", err
	}
	return target.client.JSON(ctx, "GET", path, nil)
}

func legacyWait(ctx context.Context) (any, error) {
	target, err := mcpPollerTarget()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	messages, errs := startPoller(ctx, target)
	select {
	case msg := <-messages:
		return msg, nil
	case err := <-errs:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// mcpOptionalClient returns a Client using the optional account API token
// (Free or Pro) under cfgMu read lock while reading the saved token.
func mcpOptionalClient() *client.Client {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	return newAPIClient(optionalAPIToken())
}

// mcpCreateClient resolves account-creation auth and constructs a Client
// atomically under cfgMu read lock so cfg.API is never read unlocked.
func mcpCreateClient() (*client.Client, error) {
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	token, err := resolveCreateAuth()
	if err != nil {
		return nil, err
	}
	return mailboxClient(token), nil
}

func registerLegacyTools(s *mcp.Server) {
	type credInput struct {
		Address  string `json:"address" jsonschema:"Username for automatic domain assignment, or a full email address."`
		Password string `json:"password,omitempty" jsonschema:"Omit to generate a password."`
	}
	type addrInput struct {
		Address string `json:"address"`
	}
	type inboxInput struct {
		Page int `json:"page,omitempty"`
	}
	addMCPTool(s, "create_account", "Create and activate a saved mailbox using a username or full email address.", func(ctx context.Context, _ map[string]any, in credInput) (any, error) {
		c, err := mcpCreateClient()
		if err != nil {
			return nil, err
		}
		return createSavedMailbox(ctx, c, in.Address, in.Password)
	})
	addMCPTool(s, "quick_account", "Create and activate a random saved mailbox. Returns address and password.", func(ctx context.Context, _ map[string]any, _ emptyInput) (any, error) {
		c, err := mcpCreateClient()
		if err != nil {
			return nil, err
		}
		return createSavedMailbox(ctx, c, "", "")
	})
	addMCPTool(s, "whoami", "Show current mailbox address, quota and usage.", func(ctx context.Context, _ map[string]any, _ emptyInput) (any, error) {
		target, err := mcpPollerTarget()
		if err != nil {
			return nil, err
		}
		return target.client.JSON(ctx, "GET", target.accountPath, nil)
	})
	addMCPTool(s, "inbox", "List messages in the current mailbox.", func(ctx context.Context, _ map[string]any, in inboxInput) (any, error) {
		target, err := mcpPollerTarget()
		if err != nil {
			return nil, err
		}
		return target.client.JSON(ctx, "GET", fmt.Sprintf("%s/messages?page=%d", target.accountPath, max(in.Page, 1)), nil)
	})
	addMCPTool(s, "delete_account", "Permanently delete the current mailbox and all its messages.", func(ctx context.Context, _ map[string]any, _ emptyInput) (any, error) {
		cfgMu.RLock()
		addr := cfg.ActiveMailbox
		saved := cfg.Mailboxes[addr]
		remove := flagToken == "" && flagAccount == "" && saved != nil
		target, err := pollerTargetFromConfig()
		cfgMu.RUnlock()
		if err != nil {
			return nil, err
		}
		if _, err := target.client.Request(ctx, "DELETE", target.accountPath, nil); err != nil {
			return nil, err
		}
		if !remove {
			return "Account deleted.", nil
		}
		err = cfgAtomicSave(func(next *config.Config) error {
			if next.Mailboxes[addr] == saved {
				next.RemoveMailbox(addr)
			}
			return nil
		})
		return "Deleted: " + addr, err
	})
	addMCPTool(s, "list_accounts", "List locally saved mailbox addresses and which is active.", func(ctx context.Context, _ map[string]any, _ emptyInput) (any, error) {
		type account struct {
			Address string `json:"address"`
			Active  bool   `json:"active"`
		}
		cfgMu.RLock()
		list := make([]account, 0, len(cfg.Mailboxes))
		for addr := range cfg.Mailboxes {
			list = append(list, account{addr, addr == cfg.ActiveMailbox})
		}
		cfgMu.RUnlock()
		return map[string]any{"accounts": list}, nil
	})
	addMCPTool(s, "switch_account", "Switch the active mailbox to a saved account.", func(ctx context.Context, _ map[string]any, in addrInput) (any, error) {
		err := cfgAtomicSave(func(next *config.Config) error {
			if next.Mailboxes[in.Address] == nil {
				return fmt.Errorf("account %s not found", in.Address)
			}
			next.ActiveMailbox = in.Address
			return nil
		})
		return "Switched to " + in.Address, err
	})
}
