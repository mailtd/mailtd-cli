<p align="center">
  <a href="https://mail.td">
    <img src="https://mail.td/logo-readme.svg" width="180" alt="Mail.td">
  </a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/MCP-stdio-6366F1" alt="MCP over stdio">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-4C9A2A" alt="MIT License"></a>
</p>

# Mail.td CLI and MCP server

One Go executable for personal mailboxes, private email testing and MCP over stdio. The compiled binary runs without a Go or Node.js installation.

## Install

For the published CLI on macOS or Linux with Homebrew, run `brew install mailtd/tap/mailtd`. For a prebuilt binary, download the archive for your OS and CPU from [GitHub Releases](https://github.com/mailtd/mailtd-cli/releases), extract it and put `mailtd` (`mailtd.exe` on Windows) on your `PATH`.

These examples target the Go CLI v2. Check `mailtd --version` and `mailtd quick --help`. If the help does not mention proof of work, the installed binary may still require a token. Check `command -v mailtd` or `where.exe mailtd` on Windows. To run this exact version, use Go 1.25 or newer in the directory containing this README and `go.mod`.

```bash
go build -o mailtd .
export PATH="$PWD:$PATH"
command -v mailtd
mailtd --version
```

On Windows, build with `go build -o mailtd.exe .` and run `.\mailtd.exe --help` in PowerShell. If an older npm command is still first on your PATH, use the path to the new binary. Configure MCP hosts to launch `mailtd mcp`.

## Receive your first email

You can use a system domain without signing in. When there is no API token in the environment, command options or saved login, the CLI solves a proof of work locally. With a personal token it uses your account instead. An invalid token stops creation.

1. Run `mailtd quick` once. It creates and selects a mailbox with a six-character password containing uppercase letters, lowercase letters and digits. Save the password now. The CLI stores the mailbox token locally and cannot show the password again. Keep the output private, especially when using `--json`.
2. Send an email to the printed address from your usual mail app. Mail.td receives mail only.
3. Run `mailtd inbox`. Select the message with the arrow keys and press Enter to read it. If the list is empty, allow time for delivery and open it again.

To watch arrivals, start `mailtd watch` **before** sending another email. Press `q` in the list to quit. To reuse the same mailbox later, check `mailtd whoami` or run `mailtd accounts switch`. Running `quick` again creates a different mailbox.

For a custom username, run `mailtd create alice`. Omit the password to generate one, or use `--password-stdin`. If creation succeeds but saving the local config fails, the CLI prints the credentials and exits with code 1. Save them immediately. The previous selection remains active. Running the command again may create another mailbox.

## Connect your account

For managed mailboxes, verified custom domains or Email Testing, sign in to [API Tokens](https://mail.td/pro/tokens) and create a personal API token (`personal_full`). Enter it at the hidden Bash prompt.

```bash
read -r -s -p "Mail.td API token: " MAILTD_TOKEN </dev/tty
echo
export MAILTD_TOKEN
```

## Find help

| Goal | Command |
| --- | --- |
| Browse all commands | `mailtd --help` |
| See options and examples | `mailtd help quick` or `mailtd inbox -h` |
| Check the connection and saved credentials | `mailtd doctor` |
| Test email on a private domain | `mailtd ca --help` |
| Connect an AI assistant | `mailtd mcp --help` and [MCP setup](#mcp-server-setup) |

## Test a private inbox

Run `mailtd ca domains list` and copy an active hosted domain. Send a message to `qa@` followed by that domain from your application. You can use any local part without creating a mailbox. Run `mailtd ca inbox qa --limit 5`. Copy the ID from `msgs` and use `mailtd ca read` with that ID. To test without an external sender, [inject a test message](#inject-and-verify-a-test-message).

## Troubleshooting

- **Missing command** — Check `mailtd --version` and the executable path. Use the source build above for this checkout.
- **401 or 403** — Check that the token is active and belongs to the intended workspace. A scoped testing token cannot create a personal mailbox.
- **No active mailbox** — Run `mailtd accounts` to list local addresses, then `mailtd accounts switch`. Use `mailtd quick` only if you want a new address.
- **Empty inbox** — Check `mailtd whoami` for the selected personal address. For private testing use `mailtd ca inbox` and verify the domain and any DROP rules.

## Personal mailbox domains

`mailtd domains` and MCP `list_domains` list all system domains allowed by the server. Active Pro users also see their own verified custom domains. The CLI reads the authenticated user profile and the personal domain list using the same credential. The result excludes DNS verification secrets. Use `mailtd domains --json | jq -r '.domains[].domain'` for just the names. Use `mailtd ca domains list` for Email Testing.

## Saved mailboxes

- To save your personal API token between sessions, run `mailtd auth login "$MAILTD_TOKEN"`, then `unset MAILTD_TOKEN`. The config stores credentials in plain text. Run `mailtd auth logout` to remove the saved API token.
- `mailtd inbox`, `mailtd read <message_id>`, `mailtd delete-msg <message_id>`, `mailtd wait` and `mailtd watch` operate on the selected mailbox. Watch checks for new mail every two seconds. Interactive mode keeps the 100 most recent deliveries on screen. JSON output streams new arrivals without that history limit. Use `mailtd --help` to inspect the full command tree.
- `mailtd accounts list` queries the server. Supply an account ID to `inbox`, `read` or `wait` for API v2.

## Environment Variables

- `MAILTD_TOKEN` — Unified `td_` API token (used for personal mailboxes and as default for Email Testing).
- `MAILTD_CATCHALL_TOKEN` — Optional Email Testing-scoped `td_` token (see credential selection below).
- `MAILTD_CATCHALL_DOMAIN` — Default private inbox domain (defaults to `private`).
- `MAILTD_BASE_URL` — Optional API v2 base URL override (defaults to `https://api.mail.td/api/v2`).
- `MAILTD_API` or `--api` sets the origin for saved mailboxes and API v2. Use `--base-url` for an explicit v2 override.

## Quick start

For scripting, set `MAILTD_TOKEN` in your shell or CI secret store. The following commands do not modify your account.

```bash
mailtd --version
mailtd domains --json
mailtd accounts list --page-size 10
mailtd ca domains list
mailtd ca inbox alice --limit 5
mailtd ca read --help
```

### Inject and verify a test message

Run this Bash example in a test workspace with a write-capable token and an active hosted domain. It uses [jq](https://jqlang.org/) to select your domain and the exact message returned by HTTP injection. Injection exercises private inbox storage and rules without sending SMTP mail. The message remains in the inbox. A DROP rule stops the script before the read.

```bash
(
  set -euo pipefail
  domain=$(mailtd ca domains list --json |
    jq -er 'first(.domains[] | select(.is_hosted_subdomain and .status == "active") | .domain)')
  id=$(mailtd ca inject qa --domain "$domain" \
    --from billing@example.com --subject 'Monthly invoice #1042' \
    --text 'Your invoice for $49.00 is ready.' --json |
    jq -er 'if .dropped then error("Message dropped by a rule") else .id end')
  mailtd ca read "$id" --domain "$domain" --json |
    jq -e '.subject == "Monthly invoice #1042"'
  mailtd ca read "$id" --domain "$domain" --raw > "$id.eml"
  printf 'Saved %s.eml\n' "$id"
)
```

### Output and exit codes

- `--json` writes results to stdout and errors to stderr. `ca read --raw` writes the original bytes. With `--json` it returns a `base64` field.
- Exit `0` means the request succeeded, `1` indicates an API or runtime failure and `2` indicates incorrect usage or an invalid base URL. Check `.found` for `mailtd wait` and `.msgs` for `mailtd ca wait` when testing delivery.
- API v2 HTTP 429 and 503 are retried only for read-only requests. Writes are never retried on network or HTTP errors. Only an explicit proof challenge permits a new creation attempt at a higher difficulty, up to three times.

### Deletion safeguards

- `mailtd delete <account_id> <message_id>` requires both IDs. Replace any old single-ID delete command with `mailtd accounts delete <account_id>` only when you intend to remove the whole mailbox.
- `mailtd ca clear <inbox>` clears a named inbox across the selected domains. The default `private` can match multiple domains. Pass `--domain` to narrow the scope.
- To clear every inbox on **one** domain, use `mailtd ca clear --all --domain <exact_domain>`. MCP `catchall_clear` requires `inbox`. Set it to `"*"` only with an exact domain. Omitting an inbox no longer clears mail.

## Credentials and permissions

Top-level `tokens`, `webhooks`, `ca teams list` and `ca domains switch-mode` use `MAILTD_TOKEN`. Other `ca` commands use `MAILTD_CATCHALL_TOKEN` when configured, otherwise `MAILTD_TOKEN`. `--token` explicitly overrides the credential. Requests never retry with another identity. Bearer tokens are bound to a workspace and ignore the optional `MAILTD_TENANT_ID` header.

A proxy prefix in `MAILTD_BASE_URL` gets `/api/v2` appended. For an existing gateway that routes a custom path directly to v2, set `MAILTD_EXACT_BASE_URL=1`.

```bash
mailtd tokens list
mailtd webhooks list
mailtd ca webhooks list
mailtd ca teams list
mailtd ca members list
mailtd ca billing plan
mailtd ca inbound list
```

- Administrators can issue scoped tokens in personal and team workspaces. Use `read`, `write` or `admin`. Omission defaults to `admin`. Never pass `--scope` with `personal_full`. Protect one-time credentials in CLI and MCP output.
- Domain mode changes require the personal owner and can delete mail. Single-message deletion requires write permission. When a rule drops an injected message, the response contains `dropped: true` without a message ID.
- Member changes require admin permission. Invitations require Plus. Use `ca members update ID --role member` or `ca members remove ID`. The owner cannot be reassigned.
- Inbound metadata is readable with read permission. Creation, rotation and deletion require admin permission. CLI and MCP default to generic HMAC. Choose `none` explicitly for an open endpoint. Use `ca inbound get ID`, `ca inbound rotate ID` or `ca inbound delete ID`.
- `ca teams browser` and `ca billing browser` print console links. Accept or decline invitations and manage checkout in an authenticated browser session.

## MCP workspace and tools

Run `list_domains` to discover available domains. Use `tools/list` to see the schemas for the installed version.

| Task | Saved mailbox | Managed mailbox (personal token) |
| --- | --- | --- |
| Create | `quick_account` or `create_account` with a username or full address | `create_mailbox` with address and password |
| List | `list_accounts` shows local addresses. Select one with `switch_account`. | `list_mailboxes` returns up to 30 accounts. Pass the previous `next_cursor` as `cursor`, or search by address with `q`. Search has no pagination. |
| Read | `inbox`, then `read_message` with `id` | `list_messages` with `account_id`, then `read_message` with `account_id` and `message_id` |
| Wait | `wait_for_email` watches for new deliveries on the active mailbox. Check `inbox` for earlier messages. | `wait_for_email` with `account_id` includes existing mail on the first page. Filters `subject` and `from` are optional. |

Both waits default to 30 seconds. Set `timeout_seconds` to change the duration. A timeout returns `{"found":false,"message":null}`. A new saved-mailbox delivery returns the message directly. If a creation result includes `save_error`, keep the returned credentials and stop. The new mailbox exists but is not active.

`list_webhooks` defaults to `workspace: "personal"`. All `catchall_*` tools default to `workspace: "catchall"`. Set this argument to select the other configured credential per call. For team access configure a token bound to that team.

| Permission | Tools |
| --- | --- |
| Read | `catchall_list_domains`, `catchall_inbox`, `catchall_wait_for_email`, `catchall_read_message`, `catchall_list_rules`, `catchall_get_rule`, `catchall_list_rule_deliveries`, `catchall_list_inbound_endpoints`, `catchall_get_inbound_endpoint`, `catchall_list_attachments`, `catchall_download_attachment`, `catchall_stats` |
| Write | `catchall_inject_email`, `catchall_clear`, `catchall_delete_message` and reads with `delete` |
| Admin | `catchall_create_rule`, `catchall_update_rule`, `catchall_enable_rule`, `catchall_disable_rule`, `catchall_delete_rule`, `catchall_create_inbound_endpoint`, `catchall_rotate_inbound_endpoint`, `catchall_delete_inbound_endpoint` |

Rule operations use an exact domain. Supply `rule_id` for an existing rule and the API body as `rule` for create or update. Endpoint operations use `endpoint_id`. Attachment downloads take `message_id` and `att_id` and return base64, filename and content type. Use `tools/list` for schemas.

## MCP Server Setup

Set the host command to `mailtd` and its only argument to `mcp`. If your desktop app cannot find it, use the absolute path from `command -v mailtd` or `where.exe mailtd`. Restart the host after editing its config.

### No API token

For Claude Desktop (`claude_desktop_config.json`) or Cursor (`.cursor/mcp.json`), use the following configuration. For VS Code (`.vscode/mcp.json`), change the top-level key to `servers` and set `"type": "stdio"` in the `mailtd` object.

```json
{
  "mcpServers": {
    "mailtd": { "command": "mailtd", "args": ["mcp"] }
  }
}
```

For Claude Code, run `claude mcp add mailtd -- mailtd mcp`. Omit any saved personal login or inherited `MAILTD_TOKEN` to test guest creation. Ask the agent to run `quick_account` once, then `whoami`. Keep the generated password private.

### With a personal API token

Use the host's secret settings when available. In a private Claude Desktop or Cursor config, replace the placeholder below. Never commit credentials or paste them into a chat prompt.

```json
{
  "mcpServers": {
    "mailtd": {
      "command": "mailtd",
      "args": ["mcp"],
      "env": { "MAILTD_TOKEN": "td_YOUR_API_TOKEN" }
    }
  }
}
```

For Claude Code, [set the token in Bash](#connect-your-account) first, then register it locally.

```bash
claude mcp add mailtd -e MAILTD_TOKEN="${MAILTD_TOKEN:?Set MAILTD_TOKEN first}" -- mailtd mcp
```

Ask the agent to run `list_mailboxes` to verify personal access. Listing system domains alone does not verify authentication.

### VS Code

In [`.vscode/mcp.json`](https://code.visualstudio.com/docs/agents/reference/mcp-configuration), use an input prompt for your token.

```json
{
  "inputs": [
    { "id": "mailtd-token", "type": "promptString", "description": "Mail.td API token", "password": true }
  ],
  "servers": {
    "mailtd": {
      "type": "stdio",
      "command": "mailtd",
      "args": ["mcp"],
      "env": { "MAILTD_TOKEN": "${input:mailtd-token}" }
    }
  }
}
```

## Development

Run these checks from the CLI module root.

```bash
go test -race ./...
go vet ./...
```

## Documentation

[Mail.td API reference](https://mail.td/api)

## License

MIT
