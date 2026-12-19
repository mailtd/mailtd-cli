package cmd

import (
	"encoding/json"
	"strconv"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

func newRulesCommand() *cobra.Command {
	list := domainAction("list", "List routing rules", cobra.NoArgs,
		func(cmd *cobra.Command, ca *client.Client, domain string, _ []string) (any, error) {
			return ca.ListRules(cmd.Context(), domain)
		})
	return managementGroup("rules", "Manage routing rules on an exact domain", list,
		newRuleWriteCommand("create", "Create a routing rule (admin)", cobra.NoArgs),
		newRuleWriteCommand("update <id>", "Update supplied rule fields (admin)", cobra.ExactArgs(1)),
		domainAction("get <id>", "Show a rule", cobra.ExactArgs(1),
			func(cmd *cobra.Command, ca *client.Client, domain string, args []string) (any, error) {
				return ca.GetRule(cmd.Context(), domain, args[0])
			}),
		domainAction("delete <id>", "Delete a rule (admin)", cobra.ExactArgs(1),
			func(cmd *cobra.Command, ca *client.Client, domain string, args []string) (any, error) {
				return deletedResult(args[0], ca.DeleteRule(cmd.Context(), domain, args[0]))
			}),
		domainAction("enable <id>", "Enable a rule and reset failures (admin)", cobra.ExactArgs(1),
			func(cmd *cobra.Command, ca *client.Client, domain string, args []string) (any, error) {
				return ca.EnableRule(cmd.Context(), domain, args[0])
			}),
		domainAction("disable <id>", "Disable a rule (admin)", cobra.ExactArgs(1),
			func(cmd *cobra.Command, ca *client.Client, domain string, args []string) (any, error) {
				return ca.DisableRule(cmd.Context(), domain, args[0])
			}),
		domainAction("deliveries <id>", "List recent rule deliveries", cobra.ExactArgs(1),
			func(cmd *cobra.Command, ca *client.Client, domain string, args []string) (any, error) {
				return ca.ListRuleDeliveries(cmd.Context(), domain, args[0])
			}),
	)
}

func newRuleWriteCommand(use, short string, args cobra.PositionalArgs) *cobra.Command {
	var name, match, conditionsJSON, actionsJSON string
	var priority string
	var enabled bool
	action := domainAction(use, short, args,
		func(cmd *cobra.Command, ca *client.Client, domain string, args []string) (any, error) {
			if match != "" && match != "ALL" && match != "ANY" && match != "ALWAYS_MATCH" {
				return nil, usageError("--match must be ALL, ANY or ALWAYS_MATCH")
			}
			var conditions []client.RuleCondition
			if conditionsJSON != "" {
				if err := json.Unmarshal([]byte(conditionsJSON), &conditions); err != nil || conditions == nil {
					return nil, usageError("--conditions must be a JSON array of rule conditions")
				}
				for _, condition := range conditions {
					if condition.Field == "" || condition.Operation == "" || condition.Value == "" {
						return nil, usageError("each condition must specify field, operation and value")
					}
				}
			}
			var actions []client.RuleAction
			if actionsJSON != "" {
				if err := json.Unmarshal([]byte(actionsJSON), &actions); err != nil || len(actions) == 0 {
					return nil, usageError("--actions must be a nonempty JSON array of rule actions")
				}
				for _, action := range actions {
					if action.Action == "" {
						return nil, usageError("each entry in --actions needs an action field")
					}
				}
			}

			var priorityValue *int
			if priority != "" {
				n, err := strconv.ParseInt(priority, 10, 32)
				if err != nil {
					return nil, usageError("--priority must be a signed 32-bit integer")
				}
				value := int(n)
				priorityValue = &value
			}
			enabledValue := suppliedFlag(cmd, "enabled", &enabled)
			if cmd.Name() == "create" {
				if name == "" || actions == nil {
					return nil, usageError("rules create requires --name and --actions")
				}
				return ca.CreateRule(cmd.Context(), domain, client.CreateRuleRequest{
					Name:       name,
					MatchType:  match,
					Priority:   priorityValue,
					Enabled:    enabledValue,
					Conditions: conditions,
					Actions:    actions,
				})
			}
			req := client.UpdateRuleRequest{
				Name:       suppliedFlag(cmd, "name", &name),
				MatchType:  suppliedFlag(cmd, "match", &match),
				Priority:   priorityValue,
				Enabled:    enabledValue,
				Conditions: suppliedFlag(cmd, "conditions", &conditions),
				Actions:    suppliedFlag(cmd, "actions", &actions),
			}
			if req == (client.UpdateRuleRequest{}) {
				return nil, usageError("rules update requires at least one field")
			}
			return ca.UpdateRule(cmd.Context(), domain, args[0], req)
		})
	defaultMatch := ""
	required := ""
	if action.Name() == "create" {
		defaultMatch = "ALL"
		required = " (required)"
	}
	f := action.Flags()
	f.StringVar(&name, "name", "", "Rule name"+required)
	f.StringVar(&match, "match", defaultMatch, "ALL, ANY or ALWAYS_MATCH")
	f.StringVar(&priority, "priority", "", "Integer rule priority")
	f.BoolVar(&enabled, "enabled", false, "Enable the rule or use --enabled=false to disable it")
	f.StringVar(&conditionsJSON, "conditions", "", "JSON array of conditions")
	f.StringVar(&actionsJSON, "actions", "", "JSON array of actions"+required)
	return action
}
