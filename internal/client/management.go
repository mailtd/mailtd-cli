package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
)

// The CLI and MCP share these request types. MCP also uses their JSON tags
// to distinguish required creation fields from optional updates.
type RuleCondition struct {
	Field     string `json:"field"`
	Operation string `json:"operation"`
	Value     string `json:"value"`
}

type RuleAction struct {
	Action     string `json:"action"`
	ActionData any    `json:"action_data,omitempty"`
}

type CreateRuleRequest struct {
	Name       string          `json:"name"`
	Priority   *int            `json:"priority,omitempty"`
	Enabled    *bool           `json:"enabled,omitempty"`
	MatchType  string          `json:"match_type"`
	Conditions []RuleCondition `json:"conditions,omitempty"`
	Actions    []RuleAction    `json:"actions"`
}

type UpdateRuleRequest struct {
	Name       *string          `json:"name,omitempty"`
	Priority   *int             `json:"priority,omitempty"`
	Enabled    *bool            `json:"enabled,omitempty"`
	MatchType  *string          `json:"match_type,omitempty"`
	Conditions *[]RuleCondition `json:"conditions,omitempty"`
	Actions    *[]RuleAction    `json:"actions,omitempty"`
}

type CreateInboundEndpointRequest struct {
	DomainID      int64  `json:"domain_id"`
	Name          string `json:"name,omitempty"`
	HMACProvider  string `json:"hmac_provider,omitempty"`
	SigningSecret string `json:"signing_secret,omitempty"`
}

type RotateInboundSecretRequest struct {
	SigningSecret string `json:"signing_secret,omitempty"`
}

func (c *Client) ListDomains(ctx context.Context) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, "/domains", nil)
}

func (c *Client) ListWebhooks(ctx context.Context) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, "/webhooks", nil)
}

func (c *Client) ListTokens(ctx context.Context) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, "/tokens", nil)
}

func (c *Client) GetTeamStats(ctx context.Context, days int) (json.RawMessage, error) {
	path := "/team/stats"
	if days > 0 {
		path += "?days=" + strconv.Itoa(days)
	}
	return c.JSON(ctx, http.MethodGet, path, nil)
}

func rulePath(domain, id string) string {
	return DomainPath(domain) + "/rules/" + url.PathEscape(id)
}

func (c *Client) ListRules(ctx context.Context, domain string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, DomainPath(domain)+"/rules", nil)
}

func (c *Client) CreateRule(ctx context.Context, domain string, rule CreateRuleRequest) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodPost, DomainPath(domain)+"/rules", rule)
}

func (c *Client) GetRule(ctx context.Context, domain, id string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, rulePath(domain, id), nil)
}

func (c *Client) UpdateRule(ctx context.Context, domain, id string, rule UpdateRuleRequest) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodPut, rulePath(domain, id), rule)
}

func (c *Client) EnableRule(ctx context.Context, domain, id string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodPost, rulePath(domain, id)+"/enable", nil)
}

func (c *Client) DisableRule(ctx context.Context, domain, id string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodPost, rulePath(domain, id)+"/disable", nil)
}

func (c *Client) ListRuleDeliveries(ctx context.Context, domain, id string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, rulePath(domain, id)+"/deliveries", nil)
}

func (c *Client) DeleteRule(ctx context.Context, domain, id string) error {
	_, err := c.Request(ctx, http.MethodDelete, rulePath(domain, id), nil)
	return err
}

func (c *Client) ListInboundEndpoints(ctx context.Context) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, "/inbound-endpoints", nil)
}

func (c *Client) CreateInboundEndpoint(ctx context.Context, endpoint CreateInboundEndpointRequest) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodPost, "/inbound-endpoints", endpoint)
}

func (c *Client) GetInboundEndpoint(ctx context.Context, id string) (json.RawMessage, error) {
	return c.JSON(ctx, http.MethodGet, "/inbound-endpoints/"+url.PathEscape(id), nil)
}

func (c *Client) RotateInboundEndpoint(ctx context.Context, id string, secret RotateInboundSecretRequest) (json.RawMessage, error) {
	var body any
	if secret.SigningSecret != "" {
		body = secret
	}
	return c.JSON(ctx, http.MethodPost, "/inbound-endpoints/"+url.PathEscape(id)+"/rotate", body)
}

func (c *Client) DeleteInboundEndpoint(ctx context.Context, id string) error {
	_, err := c.Request(ctx, http.MethodDelete, "/inbound-endpoints/"+url.PathEscape(id), nil)
	return err
}
