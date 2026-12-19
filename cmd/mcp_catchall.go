package cmd

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type domainInput struct {
	workspaceInput
	Domain string `json:"domain,omitempty" jsonschema:"Private domain. Defaults to the configured domain or 'private'."`
}

func registerCatchAllTools(s *mcp.Server) {
	type inboxInput struct {
		domainInput
		Inbox string `json:"inbox,omitempty" jsonschema:"Local part or '*' for all inboxes (default '*')."`
		Limit int    `json:"limit,omitempty"`
		Tag   string `json:"tag,omitempty"`
		Full  *bool  `json:"full,omitempty" jsonschema:"Include message body previews."`
	}
	type listInput struct {
		inboxInput
		Skip          *int   `json:"skip,omitempty"`
		Cursor        string `json:"cursor,omitempty" jsonschema:"Pagination cursor. Cannot be combined with skip."`
		Sort          string `json:"sort,omitempty"`
		DecodeSubject *bool  `json:"decode_subject,omitempty"`
	}
	type waitInput struct {
		inboxInput
		Wait string `json:"wait,omitempty" jsonschema:"Long-poll duration (default 30s)."`
	}
	type messageInput struct {
		domainInput
		Inbox     string `json:"inbox,omitempty"`
		MessageID string `json:"message_id"`
	}
	type readInput struct {
		messageInput
		Delete string `json:"delete,omitempty" jsonschema:"Optional deletion delay, e.g. 0s or 5m. Requires write access."`
	}
	type downloadInput struct {
		messageInput
		AttachmentID string `json:"att_id"`
	}
	type targetInput struct {
		domainInput
		Inbox string `json:"inbox"`
	}
	type injectInput struct {
		targetInput
		privateEmail
	}
	type statsInput struct {
		workspaceInput
		Days int `json:"days,omitempty"`
	}
	addAPITool(s, "catchall_list_domains", "List private inbox domains in the workspace.", func(ctx context.Context, c mcpAPI, _ workspaceInput) (any, error) {
		return c.ListDomains(ctx)
	})
	addAPITool(s, "catchall_inbox", "List messages in a private inbox or across all inboxes.", func(ctx context.Context, c mcpAPI, in listInput) (any, error) {
		if in.Skip != nil && in.Cursor != "" {
			return nil, fmt.Errorf("use either cursor or skip")
		}
		return c.ListPrivateMessages(ctx, c.domain, in.Inbox, client.InboxQuery{
			Skip: in.Skip, Cursor: in.Cursor, Limit: in.Limit, Sort: in.Sort, Tag: in.Tag, Full: in.Full, DecodeSubject: in.DecodeSubject,
		})
	})
	addAPITool(s, "catchall_wait_for_email", "Long-poll a private inbox or all inboxes for email.", func(ctx context.Context, c mcpAPI, in waitInput) (any, error) {
		return c.ListPrivateMessages(ctx, c.domain, in.Inbox, client.InboxQuery{
			Wait: cmp.Or(in.Wait, client.DefaultInboxWait), Limit: in.Limit, Tag: in.Tag, Full: in.Full,
		})
	})
	addAPITool(s, "catchall_read_message", "Read a private message, optionally scheduling deletion.", func(ctx context.Context, c mcpAPI, in readInput) (any, error) {
		return c.ReadPrivateMessage(ctx, c.domain, in.Inbox, in.MessageID, "", in.Delete)
	})
	addAPITool(s, "catchall_clear", "Delete all messages in the named inbox. Supply '*' only to clear an exact domain.", func(ctx context.Context, c mcpAPI, in targetInput) (any, error) {
		inbox := strings.TrimSpace(in.Inbox)
		domain, err := clearDomain(c.domain, inbox)
		if err != nil {
			return nil, err
		}
		return c.ClearPrivateInbox(ctx, domain, inbox)
	})
	addAPITool(s, "catchall_inject_email", "Inject a test email on an exact private domain. Supply raw_rfc822 alone or structured fields with from and subject.", func(ctx context.Context, c mcpAPI, in injectInput) (any, error) {
		domain, err := exactDomain(c.domain)
		if err != nil {
			return nil, err
		}
		inbox := strings.TrimSpace(in.Inbox)
		payload, err := in.payload(inbox)
		if err != nil {
			return nil, err
		}
		return c.InjectPrivateMessage(ctx, domain, inbox, payload)
	})
	addAPITool(s, "catchall_list_attachments", "List private message attachment metadata.", func(ctx context.Context, c mcpAPI, in messageInput) (any, error) {
		return c.ReadPrivateMessage(ctx, c.domain, in.Inbox, in.MessageID, "attachments", "")
	})
	addAPITool(s, "catchall_download_attachment", "Download an attachment as base64 with its filename and content type.", func(ctx context.Context, c mcpAPI, in downloadInput) (any, error) {
		data, filename, contentType, err := c.DownloadPrivateAttachment(ctx, c.domain, in.Inbox, in.MessageID, in.AttachmentID)
		if err != nil {
			return nil, err
		}
		var name *string
		if filename != "" {
			name = &filename
		}
		return map[string]any{"filename": name, "content_type": contentType, "base64": data}, nil
	})
	addAPITool(s, "catchall_delete_message", "Delete one private inbox message.", func(ctx context.Context, c mcpAPI, in messageInput) (any, error) {
		return c.DeletePrivateMessage(ctx, c.domain, in.Inbox, in.MessageID)
	})
	addAPITool(s, "catchall_stats", "Read daily Catch-All usage.", func(ctx context.Context, c mcpAPI, in statsInput) (any, error) {
		return c.GetTeamStats(ctx, in.Days)
	})
	registerRuleTools(s)
	registerEndpointTools(s)
}

func addRuleTool[In any](s *mcp.Server, name, description string, run func(context.Context, mcpAPI, In) (any, error)) {
	addAPITool(s, name, description+" Requires an exact private domain.", func(ctx context.Context, c mcpAPI, in In) (any, error) {
		domain, err := exactDomain(c.domain)
		if err != nil {
			return nil, err
		}
		c.domain = domain
		return run(ctx, c, in)
	})
}

func registerRuleTools(s *mcp.Server) {
	type ruleInput struct {
		domainInput
		RuleID string `json:"rule_id"`
	}
	type createInput struct {
		domainInput
		Rule client.CreateRuleRequest `json:"rule"`
	}
	type updateInput struct {
		ruleInput
		Rule client.UpdateRuleRequest `json:"rule"`
	}
	addRuleTool(s, "catchall_list_rules", "List routing rules.", func(ctx context.Context, c mcpAPI, _ domainInput) (any, error) {
		return c.ListRules(ctx, c.domain)
	})
	addRuleTool(s, "catchall_get_rule", "Read one routing rule.", func(ctx context.Context, c mcpAPI, in ruleInput) (any, error) {
		return c.GetRule(ctx, c.domain, in.RuleID)
	})
	addRuleTool(s, "catchall_list_rule_deliveries", "List recent rule deliveries.", func(ctx context.Context, c mcpAPI, in ruleInput) (any, error) {
		return c.ListRuleDeliveries(ctx, c.domain, in.RuleID)
	})
	addRuleTool(s, "catchall_create_rule", "Create a routing rule (admin).", func(ctx context.Context, c mcpAPI, in createInput) (any, error) {
		return c.CreateRule(ctx, c.domain, in.Rule)
	})
	addRuleTool(s, "catchall_update_rule", "Update supplied rule fields (admin).", func(ctx context.Context, c mcpAPI, in updateInput) (any, error) {
		return c.UpdateRule(ctx, c.domain, in.RuleID, in.Rule)
	})
	addRuleTool(s, "catchall_enable_rule", "Enable a rule and reset failures (admin).", func(ctx context.Context, c mcpAPI, in ruleInput) (any, error) {
		return c.EnableRule(ctx, c.domain, in.RuleID)
	})
	addRuleTool(s, "catchall_disable_rule", "Disable a rule (admin).", func(ctx context.Context, c mcpAPI, in ruleInput) (any, error) {
		return c.DisableRule(ctx, c.domain, in.RuleID)
	})
	addRuleTool(s, "catchall_delete_rule", "Delete one routing rule (admin).", func(ctx context.Context, c mcpAPI, in ruleInput) (any, error) {
		return deletedResult(in.RuleID, c.DeleteRule(ctx, c.domain, in.RuleID))
	})
}

func registerEndpointTools(s *mcp.Server) {
	type endpointInput struct {
		workspaceInput
		EndpointID string `json:"endpoint_id"`
	}
	type createInput struct {
		workspaceInput
		client.CreateInboundEndpointRequest
	}
	type rotateInput struct {
		endpointInput
		client.RotateInboundSecretRequest
	}
	addAPITool(s, "catchall_list_inbound_endpoints", "List inbound endpoints.", func(ctx context.Context, c mcpAPI, _ workspaceInput) (any, error) {
		return c.ListInboundEndpoints(ctx)
	})
	addAPITool(s, "catchall_get_inbound_endpoint", "Read inbound endpoint metadata.", func(ctx context.Context, c mcpAPI, in endpointInput) (any, error) {
		return c.GetInboundEndpoint(ctx, in.EndpointID)
	})
	addAPITool(s, "catchall_create_inbound_endpoint", "Create an inbound endpoint (admin). Returns a one-time secret for generic HMAC.", func(ctx context.Context, c mcpAPI, in createInput) (any, error) {
		in.HMACProvider = cmp.Or(in.HMACProvider, "generic")
		return c.CreateInboundEndpoint(ctx, in.CreateInboundEndpointRequest)
	})
	addAPITool(s, "catchall_rotate_inbound_endpoint", "Rotate the HMAC secret (admin). Returns a one-time secret.", func(ctx context.Context, c mcpAPI, in rotateInput) (any, error) {
		return c.RotateInboundEndpoint(ctx, in.EndpointID, in.RotateInboundSecretRequest)
	})
	addAPITool(s, "catchall_delete_inbound_endpoint", "Delete an inbound endpoint (admin).", func(ctx context.Context, c mcpAPI, in endpointInput) (any, error) {
		return deletedResult(in.EndpointID, c.DeleteInboundEndpoint(ctx, in.EndpointID))
	})
}
