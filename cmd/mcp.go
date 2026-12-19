package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.AddCommand(&cobra.Command{
		Use:   "mcp",
		Short: "Run as an MCP server over standard input and output",
		Long: `Configure your MCP host to launch mailtd with the single argument mcp.
Pass MAILTD_TOKEN through the host's secret settings. The server waits for
MCP requests on stdin. It does not display an interactive command prompt.
Ask your host to list the available tools, then try list_domains.`,
		Example: "  mailtd mcp",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s := mcp.NewServer(&mcp.Implementation{Name: "mailtd", Version: Version}, nil)
			registerTools(s)
			return s.Run(cmd.Context(), &mcp.StdioTransport{})
		},
	})
}

func registerTools(s *mcp.Server) {
	registerPersonalTools(s)
	registerCatchAllTools(s)
	registerLegacyTools(s)
}

func textResult(text string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

func errResult(err error) *mcp.CallToolResult {
	var detail any = map[string]string{"error": "tool_error", "message": err.Error()}

	var api *client.APIError
	if errors.As(err, &api) {
		detail = api
	}
	data, marshalErr := json.MarshalIndent(detail, "", "  ")
	if marshalErr != nil {
		data = []byte(`{"error":"tool_error","message":"Cannot encode API error"}`)
	}
	result := textResult(string(data))
	result.IsError = true
	return result
}

func toolResult(data any, err error) *mcp.CallToolResult {
	if err != nil {
		return errResult(err)
	}
	if text, ok := data.(string); ok {
		return textResult(text)
	}
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return errResult(err)
	}
	return textResult(string(b))
}

type emptyInput struct{}

type mcpAPI struct {
	*client.Client
	domain string
}

func mcpAPIFor(name string, args map[string]any) (mcpAPI, error) {
	workspace, _ := args["workspace"].(string)
	if workspace == "" {
		workspace = "personal"
		if strings.HasPrefix(name, "catchall_") {
			workspace = "catchall"
		}
	}
	cfgMu.RLock()
	defer cfgMu.RUnlock()
	domain, _ := args["domain"].(string)
	if domain == "" {
		domain = flagDomain
	}
	c, err := apiClient(workspace)
	return mcpAPI{c, strings.TrimSpace(domain)}, err
}

// Use the MCP SDK's low-level handler so argument errors are reported as tool
// results. Only malformed RPC parameters should fail the protocol request.
func addMCPTool[In any](s *mcp.Server, name, description string, run func(context.Context, map[string]any, In) (any, error)) {
	schema, err := jsonschema.For[In](nil)
	if err != nil {
		panic(err)
	}
	configureMCPSchema(schema, name)
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(err)
	}
	tool := &mcp.Tool{Name: name, Description: description, InputSchema: schema}
	switch name {
	case "delete_account", "delete_message", "delete_mailbox",
		"catchall_delete_message", "catchall_clear", "catchall_read_message",
		"catchall_delete_rule", "catchall_delete_inbound_endpoint", "catchall_rotate_inbound_endpoint":
		tool.Annotations = &mcp.ToolAnnotations{DestructiveHint: jsonschema.Ptr(true)}
	}
	s.AddTool(tool, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		raw := req.Params.Arguments
		if len(raw) == 0 {
			raw = json.RawMessage("{}")
		}
		var args map[string]any
		if err := json.Unmarshal(raw, &args); err != nil || args == nil {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "Tool arguments must be an object"}
		}
		if err := resolved.Validate(args); err != nil {
			return errResult(err), nil
		}
		for key, v := range args {
			str, ok := v.(string)
			if !ok {
				continue
			}
			value := strings.TrimSpace(str)
			if value == "" {
				return errResult(fmt.Errorf("expected a non-empty string for %s", key)), nil
			}
			pathArg := key == "id" || strings.HasSuffix(key, "_id") || key == "domain" || key == "inbox"
			if pathArg && (value == "." || value == ".." || strings.ContainsAny(value, "/\\")) {
				return errResult(fmt.Errorf("invalid argument: %s", key)), nil
			}
		}
		var in In
		if err := json.Unmarshal(raw, &in); err != nil {
			return errResult(err), nil
		}
		return toolResult(run(ctx, args, in)), nil
	})
}

func addAPITool[In any](s *mcp.Server, name, description string, run func(context.Context, mcpAPI, In) (any, error)) {
	addMCPTool(s, name, description, func(ctx context.Context, args map[string]any, in In) (any, error) {
		// Legacy variants are selected only by their complete argument set.
		// A partial v2 message reference must never target the active mailbox.
		switch name {
		case "read_message", "delete_message":
			if id, ok := args["id"].(string); ok && len(args) == 1 {
				return legacyMessage(ctx, id, name == "delete_message")
			}
			if args["id"] != nil || args["account_id"] == nil || args["message_id"] == nil {
				return nil, fmt.Errorf("supply account_id and message_id together, or id alone")
			}
		case "wait_for_email":
			if len(args) == 0 {
				return legacyWait(ctx)
			}
			if args["account_id"] == nil {
				return nil, fmt.Errorf("wait options require account_id")
			}
		}
		api, err := mcpAPIFor(name, args)
		if err != nil {
			return nil, err
		}
		return run(ctx, api, in)
	})
}

// Request structs use pointers for optional values. Omission is valid,
// but an explicit null must not silently select a default or a wider scope.
func configureMCPSchema(schema *jsonschema.Schema, name string) {
	for key, field := range schema.Properties {
		if len(field.Types) == 2 && field.Types[0] == "null" {
			field.Type, field.Types = field.Types[1], nil
		}
		if field.Type == "string" && key != "value" {
			field.MinLength = jsonschema.Ptr(1)
		}
		switch key {
		case "workspace":
			field.Enum = []any{"personal", "catchall"}
			if strings.HasPrefix(name, "catchall_") {
				field.Default = json.RawMessage(`"catchall"`)
			}
		case "sort":
			field.Enum = []any{"ascending", "descending"}
		case "match_type":
			field.Enum = []any{"ALL", "ANY", "ALWAYS_MATCH"}
		case "rule":
			field.MinProperties = jsonschema.Ptr(1)
		case "hmac_provider":
			field.Enum = []any{"generic", "none"}
			field.Default = json.RawMessage(`"generic"`)
		case "domain_id":
			field.Minimum, field.Maximum = jsonschema.Ptr(1.0), jsonschema.Ptr(9007199254740991.0)
		case "days":
			field.Minimum, field.Maximum = jsonschema.Ptr(1.0), jsonschema.Ptr(30.0)
		case "skip":
			field.Minimum, field.Maximum = jsonschema.Ptr(0.0), jsonschema.Ptr(2000.0)
		case "limit":
			field.Minimum, field.Maximum = jsonschema.Ptr(1.0), jsonschema.Ptr(100.0)
		case "page":
			field.Minimum = jsonschema.Ptr(1.0)
		}
		configureMCPSchema(field, name)
		if field.Items != nil {
			configureMCPSchema(field.Items, name)
		}
	}
}
