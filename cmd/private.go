package cmd

import (
	"strings"

	"github.com/mailtd/mailtd-cli/internal/client"
	"github.com/spf13/cobra"
)

func init() {
	registerPrivate(caCmd)
}

func registerPrivate(c *cobra.Command) {
	c.AddCommand(privateInbox(false), privateInbox(true), privateRead(), privateInject(), privateDelete(), privateClear())
}

func privateInbox(wait bool) *cobra.Command {
	var opts client.InboxQuery
	var full, decode bool
	var skip int
	c := &cobra.Command{Use: "inbox [inbox]", Short: "List private messages", Args: cobra.MaximumNArgs(1)}
	f := c.Flags()
	f.IntVar(&opts.Limit, "limit", 0, "Page size (1–100)")
	f.StringVar(&opts.Tag, "tag", "", "Filter by tag")
	f.BoolVar(&full, "full", false, "Include message bodies")
	f.BoolVar(&decode, "decode-subject", false, "Decode encoded subjects")
	if wait {
		c.Use = "wait [inbox]"
		c.Short = "Wait for private mail with one long poll"
		c.Long = `Return matching messages immediately if available, otherwise wait up to
60 seconds. Omit the inbox to include all local parts. An empty msgs list
means the wait ended without a match.`
		c.Example = `  mailtd ca wait qa --wait 30s
  mailtd ca wait --domain "$DOMAIN" --wait 1m --limit 1`
		f.StringVar(&opts.Wait, "wait", client.DefaultInboxWait, "Long-poll duration (up to 60s)")
	} else {
		c.Long = `List private messages. For qa on a hosted domain, pass qa as the inbox.
Omit the inbox to include every address. Use --domain to limit the search
to one domain from 'mailtd ca domains list'.`
		c.Example = `  mailtd ca inbox qa --limit 5
  mailtd ca inbox --domain "$DOMAIN" --json`
		f.StringVar(&opts.Cursor, "cursor", "", "Cursor from the previous response")
		f.IntVar(&skip, "skip", 0, "Offset (0–2000)")
		f.StringVar(&opts.Sort, "sort", "", "ascending or descending")
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		var inbox string
		if len(args) > 0 {
			inbox = args[0]
		}
		if f.Changed("limit") && (opts.Limit < 1 || opts.Limit > 100) {
			return usageError("--limit must be 1–100")
		}
		if f.Changed("skip") {
			if opts.Cursor != "" {
				return usageError("use either --cursor or --skip")
			}
			if skip < 0 || skip > 2000 {
				return usageError("--skip must be 0–2000")
			}
			opts.Skip = &skip
		}
		if opts.Sort != "" && opts.Sort != "ascending" && opts.Sort != "descending" {
			return usageError("--sort must be ascending or descending")
		}
		opts.Full = suppliedFlag(cmd, "full", &full)
		opts.DecodeSubject = suppliedFlag(cmd, "decode-subject", &decode)
		api, err := apiClient("catchall")
		if err != nil {
			return err
		}
		page, err := api.ListPrivateMessages(cmd.Context(), flagDomain, inbox, opts)
		return writeResult(cmd, page, err)
	}
	return c
}

func privateRead() *cobra.Command {
	var inbox, del string
	c := &cobra.Command{Use: "read <message_id>", Short: "Read a message or one of its parts", Args: cobra.ExactArgs(1)}
	f := c.Flags()
	c.Long = `Use a message ID from msgs[].id in 'mailtd ca inbox --json'.
Choose one format at a time. Redirect --raw to save the original email.
Using --delete schedules deletion and requires write access.`
	c.Example = `  mailtd ca read "$MESSAGE_ID"
  mailtd ca read "$MESSAGE_ID" --headers
  mailtd ca read "$MESSAGE_ID" --raw > message.eml`
	f.StringVar(&inbox, "inbox", "", "Restrict the lookup to this inbox")
	f.StringVar(&del, "delete", "", "Delete after reading the full message (e.g. 5m)")
	formats := []string{"headers", "links", "linksfull", "smtplog", "text", "textplain", "texthtml", "attachments", "raw"}
	for _, format := range formats {
		f.Bool(format, false, "Return only "+format)
	}
	c.RunE = func(cmd *cobra.Command, args []string) error {
		selected := ""
		for _, name := range formats {
			if on, _ := f.GetBool(name); on {
				if selected != "" || del != "" {
					return usageError("choose one message format or --delete")
				}
				selected = name
			}
		}
		api, err := apiClient("catchall")
		if err != nil {
			return err
		}
		result, err := api.ReadPrivateMessage(cmd.Context(), flagDomain, inbox, args[0], selected, del)
		if err != nil {
			return err
		}
		if data, ok := result.([]byte); ok {
			// Pipes get exact message bytes unless --json was explicitly set.
			if !flagJSON || !f.Changed("json") {
				_, err = cmd.OutOrStdout().Write(data)
				return err
			}
			if selected == "raw" {
				result = map[string][]byte{"base64": data}
			} else {
				result = string(data)
			}
		}
		return writeResult(cmd, result, nil)
	}
	return c
}

type privateEmail struct {
	From    string         `json:"from,omitempty"`
	Subject string         `json:"subject,omitempty"`
	Text    *string        `json:"text,omitempty"`
	HTML    *string        `json:"html,omitempty"`
	Headers map[string]any `json:"headers,omitempty"`
	Raw     string         `json:"raw_rfc822,omitempty"`
}

func (email privateEmail) payload(inbox string) (any, error) {
	if inbox == "" || inbox == "*" {
		return nil, usageError("inject requires an exact inbox")
	}
	if email.Raw != "" {
		if email.From != "" || email.Subject != "" || email.Text != nil || email.HTML != nil || email.Headers != nil {
			return nil, usageError("use raw email alone or provide structured fields")
		}
		return []byte(email.Raw), nil
	}
	if email.From == "" || email.Subject == "" {
		return nil, usageError("supply raw email or both from and subject")
	}
	return email, nil
}

func privateInject() *cobra.Command {
	var text, html string
	var body privateEmail
	c := &cobra.Command{Use: "inject <inbox>", Short: "Inject a test message into an exact private domain", Args: cobra.ExactArgs(1)}
	f := c.Flags()
	c.Long = `Create a test message over HTTP using a token with write access.
Set DOMAIN to one active domain from 'mailtd ca domains list'. Supply
--from and --subject or use --raw alone. Inbox rules apply, so a DROP
rule can return dropped=true with no message ID.`
	c.Example = `  mailtd ca inject qa --domain "$DOMAIN" --from billing@example.com --subject "Invoice" --text "Invoice 123"
  mailtd ca inbox qa --domain "$DOMAIN" --limit 1`
	f.StringVar(&body.Raw, "raw", "", "Raw RFC 5322 message")
	f.StringVar(&body.From, "from", "", "Sender address")
	f.StringVar(&body.Subject, "subject", "", "Subject line")
	f.StringVar(&text, "text", "", "Plain text body")
	f.StringVar(&html, "html", "", "HTML body")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		domain, err := exactDomain(flagDomain)
		if err != nil {
			return err
		}
		inbox := strings.TrimSpace(args[0])
		body.Text = suppliedFlag(cmd, "text", &text)
		body.HTML = suppliedFlag(cmd, "html", &html)
		payload, err := body.payload(inbox)
		if err != nil {
			return err
		}
		api, err := apiClient("catchall")
		if err != nil {
			return err
		}
		result, err := api.InjectPrivateMessage(cmd.Context(), domain, inbox, payload)
		return writeResult(cmd, result, err)
	}
	return c
}

func privateDelete() *cobra.Command {
	var inbox string
	c := &cobra.Command{Use: "delete <message_id>", Short: "Delete exactly one private message", Args: cobra.ExactArgs(1)}
	c.Flags().StringVar(&inbox, "inbox", "", "Restrict deletion to this inbox")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		api, err := apiClient("catchall")
		if err != nil {
			return err
		}
		result, err := api.DeletePrivateMessage(cmd.Context(), flagDomain, inbox, args[0])
		return writeResult(cmd, result, err)
	}
	return c
}

func privateClear() *cobra.Command {
	var all bool
	c := &cobra.Command{Use: "clear <inbox> | --all --domain <domain>", Short: "Clear a named inbox across selected domains, or all inboxes on one domain", Args: cobra.MaximumNArgs(1)}
	c.Flags().BoolVar(&all, "all", false, "Clear every inbox on one exact domain")
	c.RunE = func(cmd *cobra.Command, args []string) error {
		inbox := "*"
		if all {
			if len(args) != 0 {
				return usageError("do not combine --all with an inbox")
			}
		} else {
			if len(args) != 1 || strings.TrimSpace(args[0]) == "*" {
				return usageError("supply one inbox or use --all --domain <exact_domain>")
			}
			inbox = strings.TrimSpace(args[0])
		}
		domain, err := clearDomain(flagDomain, inbox)
		if err != nil {
			return err
		}
		api, err := apiClient("catchall")
		if err != nil {
			return err
		}
		result, err := api.ClearPrivateInbox(cmd.Context(), domain, inbox)
		return writeResult(cmd, result, err)
	}
	return c
}

// The server treats both a blank local part and "*" as a domain-wide clear.
func clearDomain(domain, inbox string) (string, error) {
	switch inbox {
	case "":
		return "", usageError("inbox is required")
	case "*":
		return exactDomain(domain)
	default:
		return domain, nil
	}
}
