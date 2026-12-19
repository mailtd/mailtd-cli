package cmd

import (
	"net/http"
	"net/url"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

func newTokensCommand(workspace string) *cobra.Command {
	list := managementAction("list", "List active API tokens", cobra.NoArgs, workspace,
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.ListTokens(cmd.Context())
		})
	get := managementAction("get <id>", "Show token metadata", cobra.ExactArgs(1), workspace,
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			return c.JSON(cmd.Context(), http.MethodGet, "/tokens/"+url.PathEscape(args[0]), nil)
		})
	var token struct {
		Name       string `json:"name"`
		AccessMode string `json:"access_mode,omitempty"`
		Scope      string `json:"scope,omitempty"`
	}
	create := managementAction("create", "Issue a token (admin, returns the token once)", cobra.NoArgs, workspace,
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			if token.Name == "" {
				return nil, usageError("tokens create requires --name")
			}
			if token.AccessMode != "" && token.AccessMode != "personal_full" && token.AccessMode != "catchall_scoped" {
				return nil, usageError("--access-mode must be personal_full or catchall_scoped")
			}
			if token.Scope != "" && (token.AccessMode == "personal_full" ||
				(token.Scope != "read" && token.Scope != "write" && token.Scope != "admin")) {
				return nil, usageError("use --scope read|write|admin with catchall_scoped")
			}
			return c.JSON(cmd.Context(), http.MethodPost, "/tokens", token)
		})
	create.Flags().StringVar(&token.Name, "name", "", "Required token name")
	create.Flags().StringVar(&token.AccessMode, "access-mode", "", "personal_full or catchall_scoped")
	create.Flags().StringVar(&token.Scope, "scope", "", "Scoped token permission (read, write or admin, defaults to admin)")
	revoke := managementAction("delete <id>", "Revoke a token", cobra.ExactArgs(1), workspace,
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			_, err := c.Request(cmd.Context(), http.MethodDelete, "/tokens/"+url.PathEscape(args[0]), nil)
			return deletedResult(args[0], err)
		})
	return managementGroup("tokens", "Manage API tokens", list, get, create, revoke)
}

func newWebhooksCommand(workspace string) *cobra.Command {
	list := managementAction("list", "List outbound webhooks and limits", cobra.NoArgs, workspace,
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.ListWebhooks(cmd.Context())
		})
	byID := func(name, short, method, suffix string) *cobra.Command {
		return managementAction(name+" <id>", short, cobra.ExactArgs(1), workspace,
			func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
				path := "/webhooks/" + url.PathEscape(args[0]) + suffix
				if method == http.MethodDelete {
					_, err := c.Request(cmd.Context(), method, path, nil)
					return deletedResult(args[0], err)
				}
				return c.JSON(cmd.Context(), method, path, nil)
			})
	}
	return managementGroup("webhooks", "Manage outbound webhooks", list,
		newWebhookWriteCommand(workspace, "create", "Create an active webhook (admin)", cobra.NoArgs),
		newWebhookWriteCommand(workspace, "update <id>", "Update supplied webhook fields (admin)", cobra.ExactArgs(1)),
		byID("get", "Show webhook details", http.MethodGet, ""),
		byID("delete", "Delete a webhook", http.MethodDelete, ""),
		byID("rotate", "Rotate the signing secret", http.MethodPost, "/rotate"),
		byID("enable", "Enable a webhook", http.MethodPost, "/enable"),
		byID("disable", "Disable a webhook", http.MethodPost, "/disable"),
		byID("deliveries", "List recent deliveries", http.MethodGet, "/deliveries"),
		byID("test", "Send a test event", http.MethodPost, "/test"),
	)
}

func newWebhookWriteCommand(workspace, use, short string, args cobra.PositionalArgs) *cobra.Command {
	var name, target, domainID, scope, kind string
	var subscribeAll, enabled bool
	action := managementAction(use, short, args, workspace,
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			body := make(map[string]any)
			if name != "" {
				body["name"] = name
			}
			if target != "" {
				body["url"] = target
			}
			if domainID != "" {
				id, err := parseDomainID(domainID)
				if err != nil {
					return nil, err
				}
				body["domain_id"] = id
			}
			if cmd.Flags().Changed("subscribe-all") {
				body["subscribe_all"] = subscribeAll
			}
			if cmd.Name() == "update" {
				if cmd.Flags().Changed("enabled") {
					body["enabled"] = enabled
				}
				if len(body) == 0 {
					return nil, usageError("webhooks update requires at least one field")
				}
				return c.JSON(cmd.Context(), http.MethodPut, "/webhooks/"+url.PathEscape(args[0]), body)
			}
			if target == "" {
				return nil, usageError("webhooks create requires --url")
			}
			if scope != "catchall" && scope != "mailboxes" {
				return nil, usageError("--scope must be mailboxes or catchall")
			}
			body["scope"] = scope
			if kind != "" {
				if kind != "http" && kind != "slack" {
					return nil, usageError("--kind must be http or slack")
				}
				if scope == "mailboxes" && kind == "slack" {
					return nil, usageError("mailboxes webhooks only support --kind http")
				}
				body["kind"] = kind
			}
			return c.JSON(cmd.Context(), http.MethodPost, "/webhooks", body)
		})
	f := action.Flags()
	f.StringVar(&name, "name", "", "Webhook name")
	f.StringVar(&target, "url", "", "Webhook URL (required on create)")
	f.StringVar(&domainID, "domain-id", "", "Limit delivery to this domain ID")
	f.BoolVar(&subscribeAll, "subscribe-all", false, "Subscribe to all messages")
	if action.Name() == "create" {
		f.StringVar(&scope, "scope", "catchall", "mailboxes or catchall")
		f.StringVar(&kind, "kind", "", "http or slack")
	} else {
		f.BoolVar(&enabled, "enabled", false, "Enable or disable the webhook")
	}
	return action
}

func newInboundCommand() *cobra.Command {
	list := managementAction("list", "List inbound endpoints", cobra.NoArgs, "catchall",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.ListInboundEndpoints(cmd.Context())
		})
	get := managementAction("get <id>", "Show endpoint metadata", cobra.ExactArgs(1), "catchall",
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			return c.GetInboundEndpoint(cmd.Context(), args[0])
		})
	var domainID string
	var endpoint client.CreateInboundEndpointRequest
	create := managementAction("create", "Create an inbound endpoint (admin)", cobra.NoArgs, "catchall",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			id, err := parseDomainID(domainID)
			if err != nil {
				return nil, err
			}
			if endpoint.HMACProvider != "generic" && endpoint.HMACProvider != "none" {
				return nil, usageError("--hmac-provider must be generic or none")
			}
			if endpoint.HMACProvider == "none" && endpoint.SigningSecret != "" {
				return nil, usageError("--signing-secret requires --hmac-provider generic")
			}
			endpoint.DomainID = id
			return c.CreateInboundEndpoint(cmd.Context(), endpoint)
		})
	create.Flags().StringVar(&domainID, "domain-id", "", "Required domain ID")
	create.Flags().StringVar(&endpoint.Name, "name", "", "Endpoint name")
	create.Flags().StringVar(&endpoint.HMACProvider, "hmac-provider", "generic", "generic or none (open endpoint)")
	create.Flags().StringVar(&endpoint.SigningSecret, "signing-secret", "", "Custom generic HMAC secret")
	var rotation client.RotateInboundSecretRequest
	rotate := managementAction("rotate <id>", "Rotate the HMAC secret (admin)", cobra.ExactArgs(1), "catchall",
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			return c.RotateInboundEndpoint(cmd.Context(), args[0], rotation)
		})
	rotate.Flags().StringVar(&rotation.SigningSecret, "signing-secret", "", "Custom generic HMAC secret")
	remove := managementAction("delete <id>", "Delete an inbound endpoint (admin)", cobra.ExactArgs(1), "catchall",
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			return deletedResult(args[0], c.DeleteInboundEndpoint(cmd.Context(), args[0]))
		})
	return managementGroup("inbound", "Manage inbound endpoints", list, get, create, rotate, remove)
}
