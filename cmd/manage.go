package cmd

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

func init() {
	registerManagement(rootCmd, caCmd)
}

func registerManagement(root, ca *cobra.Command) {
	root.AddCommand(newTokensCommand("personal"), newWebhooksCommand("personal"))
	ca.AddCommand(
		newTokensCommand("catchall"), newWebhooksCommand("catchall"),
		newCADomainsCommand(), newRulesCommand(), newInboundCommand(),
		newTeamsCommand(), newMembersCommand(), newBillingCommand(),
		newStatsCommand(), newLoadTestCommand(),
	)
}

func managementAction(use, short string, args cobra.PositionalArgs, workspace string,
	run func(*cobra.Command, *client.Client, []string) (any, error),
) *cobra.Command {
	return &cobra.Command{
		Use: use, Short: short, Args: args,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := apiClient(workspace)
			if err != nil {
				return err
			}
			data, err := run(cmd, c, args)
			return writeResult(cmd, data, err)
		},
	}
}

// A bare group runs its read-only default action (list, or plan for billing).
func managementGroup(name, short string, defaultAction *cobra.Command, others ...*cobra.Command) *cobra.Command {
	group := &cobra.Command{Use: name, Short: short, Args: cobra.NoArgs, RunE: defaultAction.RunE}
	group.AddCommand(defaultAction)
	group.AddCommand(others...)
	return group
}

func domainAction(use, short string, args cobra.PositionalArgs,
	run func(*cobra.Command, *client.Client, string, []string) (any, error),
) *cobra.Command {
	return managementAction(use, short, args, "catchall", func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
		domain, err := exactDomain(flagDomain)
		if err != nil {
			return nil, err
		}
		return run(cmd, c, domain, args)
	})
}

func suppliedFlag[T any](cmd *cobra.Command, name string, value *T) *T {
	if cmd.Flags().Changed(name) {
		return value
	}
	return nil
}

func parseDomainID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, usageError("a positive --domain-id is required")
	}
	return id, nil
}

func deletedResult(id string, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"deleted": true, "id": id}, nil
}

func newCADomainsCommand() *cobra.Command {
	list := managementAction("list", "List private domains", cobra.NoArgs, "catchall",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.ListDomains(cmd.Context())
		})
	action := func(use, short string, n cobra.PositionalArgs, workspace string) *cobra.Command {
		return managementAction(use, short, n, workspace, func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			target := flagDomain
			if len(args) > 0 {
				target = args[0]
			}
			domain, err := exactDomain(target)
			if err != nil {
				return nil, err
			}
			ctx := cmd.Context()
			path := client.DomainPath(domain)
			switch cmd.Name() {
			case "create":
				return c.JSON(ctx, http.MethodPost, "/domains", map[string]string{"domain": domain})
			case "get":
				return c.JSON(ctx, http.MethodGet, path, nil)
			case "verify":
				return c.JSON(ctx, http.MethodPost, path+"/verify", nil)
			case "delete":
				return c.JSON(ctx, http.MethodDelete, path, nil)
			case "switch-mode":
				if args[1] != "catchall" && args[1] != "mailbox" {
					return nil, usageError("mode must be catchall or mailbox")
				}
				return c.JSON(ctx, http.MethodPost, path+"/switch-mode", map[string]string{"target_mode": args[1]})
			}
			return nil, usageError("unknown domain action %q", cmd.Name())
		})
	}
	return managementGroup("domains", "Manage private domains", list,
		action("create <domain>", "Register a private domain", cobra.ExactArgs(1), "catchall"),
		action("get [domain]", "Show a domain", cobra.MaximumNArgs(1), "catchall"),
		action("verify [domain]", "Verify DNS records", cobra.MaximumNArgs(1), "catchall"),
		action("delete [domain]", "Delete a domain and its mail", cobra.MaximumNArgs(1), "catchall"),
		action("switch-mode <domain> <catchall|mailbox>", "Switch delivery mode (personal owner only, may delete mail)", cobra.ExactArgs(2), "personal"),
	)
}

func consoleLink(page string) *cobra.Command {
	return &cobra.Command{
		Use: "browser", Short: "Print the console URL", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return writeResult(cmd, map[string]string{"url": "https://mail.td/pro/" + page}, nil)
		},
	}
}

func newTeamsCommand() *cobra.Command {
	list := managementAction("list", "List personal memberships and invitations", cobra.NoArgs, "personal",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.JSON(cmd.Context(), http.MethodGet, "/teams", nil)
		})
	return managementGroup("teams", list.Short, list, consoleLink("catchall/team"))
}

func newBillingCommand() *cobra.Command {
	plan := managementAction("plan", "Show workspace plan and usage", cobra.NoArgs, "catchall",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.JSON(cmd.Context(), http.MethodGet, "/billing/plan", nil)
		})
	return managementGroup("billing", plan.Short, plan, consoleLink("billing"))
}

func newMembersCommand() *cobra.Command {
	list := managementAction("list", "List team members", cobra.NoArgs, "catchall",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			return c.JSON(cmd.Context(), http.MethodGet, "/team/members", nil)
		})
	withRole := func(use, short string) *cobra.Command {
		var role string
		action := managementAction(use, short, cobra.ExactArgs(1), "catchall",
			func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
				if role != "admin" && role != "member" && role != "viewer" {
					return nil, usageError("--role must be admin, member or viewer")
				}
				if cmd.Name() == "invite" {
					return c.JSON(cmd.Context(), http.MethodPost, "/team/members", map[string]string{"email": args[0], "role": role})
				}
				return c.JSON(cmd.Context(), http.MethodPatch, "/team/members/"+url.PathEscape(args[0]), map[string]string{"role": role})
			})
		action.Flags().StringVar(&role, "role", "", "Required role (admin, member or viewer)")
		return action
	}
	remove := managementAction("remove <id>", "Remove a member (admin)", cobra.ExactArgs(1), "catchall",
		func(cmd *cobra.Command, c *client.Client, args []string) (any, error) {
			if _, err := c.Request(cmd.Context(), http.MethodDelete, "/team/members/"+url.PathEscape(args[0]), nil); err != nil {
				return nil, err
			}
			return map[string]any{"removed": true, "id": args[0]}, nil
		})
	return managementGroup("members", "Manage team members", list,
		withRole("invite <email>", "Invite a member (Plus admin)"),
		withRole("update <id>", "Change a member's role (admin)"), remove)
}

func newStatsCommand() *cobra.Command {
	var rawDays string
	stats := managementAction("stats", "Show daily workspace usage", cobra.NoArgs, "catchall",
		func(cmd *cobra.Command, c *client.Client, _ []string) (any, error) {
			if rawDays == "" {
				return c.GetTeamStats(cmd.Context(), 0)
			}
			days, err := strconv.Atoi(rawDays)
			if err != nil || days < 1 || days > 30 {
				return nil, usageError("--days must be between 1 and 30")
			}
			return c.GetTeamStats(cmd.Context(), days)
		})
	stats.Flags().StringVar(&rawDays, "days", "", "Number of days (1 to 30)")
	return stats
}

func newLoadTestCommand() *cobra.Command {
	var minutes string
	var sessionID string
	start := domainAction("start", "Start a load test", cobra.NoArgs,
		func(cmd *cobra.Command, ca *client.Client, domain string, _ []string) (any, error) {
			duration, err := strconv.ParseUint(minutes, 10, 32)
			if err != nil {
				return nil, usageError("--duration must be a nonnegative number of minutes")
			}
			return ca.JSON(cmd.Context(), http.MethodPost, client.DomainPath(domain)+"/load-test/start", map[string]uint64{"duration_minutes": duration})
		})
	start.Flags().StringVar(&minutes, "duration", "15", "Duration in minutes (0 uses the plan default)")
	status := domainAction("status", "Show the current load test", cobra.NoArgs,
		func(cmd *cobra.Command, ca *client.Client, domain string, _ []string) (any, error) {
			return ca.JSON(cmd.Context(), http.MethodGet, client.DomainPath(domain)+"/load-test/status", nil)
		})
	stop := domainAction("stop", "Stop a load test", cobra.NoArgs,
		func(cmd *cobra.Command, ca *client.Client, domain string, _ []string) (any, error) {
			path := client.DomainPath(domain) + "/load-test/stop"
			if sessionID != "" {
				path += "?session_id=" + url.QueryEscape(sessionID)
			}
			return ca.JSON(cmd.Context(), http.MethodPost, path, nil)
		})
	stop.Flags().StringVar(&sessionID, "session-id", "", "Only stop this session")
	group := &cobra.Command{
		Use: "load-test", Short: "Manage a load test on an exact domain", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return usageError("ca load-test requires start, status or stop")
		},
	}
	group.AddCommand(start, status, stop)
	return group
}
