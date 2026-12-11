# mailtd-cli

Mail.td CLI — Developer Email Testing Platform. Instant test inboxes with REST API, WebSocket, and Webhook support.

## Installation

```bash
# From source
go install github.com/mailtd/mailtd-cli@latest

# Or download binary from GitHub Releases
```

## Authentication

Tokens are stored in your user config directory (`mailtd/config.json`). Authenticate with a Free or Pro API token (`td_...`), created at [https://mail.td/pro/tokens](https://mail.td/pro/tokens) or via the API.

```bash
mailtd auth login td_xxxxxxxx...       # save API token (Free or Pro)
mailtd quick                           # random address & password, auto-assigned domain
mailtd create alice mypassword         # custom username & password, auto-assigned domain
mailtd create alice@custom.com pass    # Pro custom domain
```

## Commands

### Mailbox Operations

#### `mailtd domains`
Show an assigned system/Pro domain plus any verified custom domains for the authenticated account.
- Uses your saved API token when available (Pro users get their configured Pro-domain probability + verified custom domains)
- Optional: `quick` and `create` assign a domain automatically

#### `mailtd create <username-or-address> [password]`
Create a new email address.
- `username-or-address`: bare username (e.g. `alice`, domain auto-assigned) or full email (e.g. `alice@custom.com`)
- `password`: optional mailbox password (interactive prompt on TTY with Enter for random; auto-generated in non-TTY; or use `--password-stdin`)
- Auto-saves token to config
- Errors: `address_taken` (409), `invalid address format` (400), `custom_domains_require_pro_plan` (400), `domain_requires_pro_plan` (403)

#### `mailtd quick`
Create a random email address instantly.
- Auto-assigns a system/Pro domain, generates random local part and password
- Prints address and password (and includes `password` in JSON output)
- Auto-saves token

#### `mailtd whoami` (alias: `me`)
Show current mailbox info: address, ID, quota usage, creation date.

#### `mailtd inbox [--page N]`
List messages in the mailbox. 30 per page.

#### `mailtd read [message-id]`
Read a message: from, subject, date, text body, attachments list.
- Interactive picker if no message-id provided
- Shows HTML notice if text body is empty

#### `mailtd source [message-id] [-o file]`
Download raw EML source. Prints to stdout or saves to file with `-o`.

#### `mailtd attachment <message-id> <index> [-o file]`
Download an attachment by index.

#### `mailtd delete-msg [message-id]`
Delete a single message.

#### `mailtd delete-account [-y]`
Delete current mailbox and all messages. Clears saved token.

#### `mailtd watch`
Watch for new emails in real-time via WebSocket. Runs until Ctrl+C.
- Prints each new email's ID, from, subject, address

#### `mailtd wait`
Wait for the next single email to arrive, then exit.
- Prints the email info and suggests `mailtd read <id>`

### Account Management

#### `mailtd accounts`
List all saved mailboxes. Active mailbox marked with `*`.

#### `mailtd accounts switch [address]`
Switch active mailbox. Interactive picker if no address provided.

#### `mailtd accounts remove <address>`
Remove a saved mailbox from local config.

#### `mailtd logout`
Remove current mailbox from saved accounts.

### Authentication

#### `mailtd auth login <api-token>`
Authenticate with an API token (`td_...`). Verifies the token against the API and saves it.
- Create tokens at https://mail.td/pro/tokens
- Token must start with `td_`

#### `mailtd auth logout`
Remove saved API token.

### Pro Commands

All Pro commands require `auth login` first.

#### `mailtd pro me`
Show Pro account info: email, status, role.

#### `mailtd pro accounts list`
List mailboxes under Pro account.

#### `mailtd pro accounts delete <id>`
Delete a Pro mailbox.

#### `mailtd pro accounts reset-password <id> <new-password>`
Reset a Pro mailbox password.

#### `mailtd pro accounts messages <id> [--page N]`
List messages for a specific Pro mailbox.

#### `mailtd pro domains list`
List custom domains with verify status and MX config.

#### `mailtd pro domains add <domain>`
Add a custom domain. Returns DNS records to configure.

#### `mailtd pro domains verify <id>`
Verify domain DNS configuration (TXT + MX records).

#### `mailtd pro domains delete <id>`
Delete a custom domain.

#### `mailtd pro webhooks list`
List webhooks with status and failure count.

#### `mailtd pro webhooks create <url> [--events e1,e2]`
Create a webhook. Default event: `email.received`. Returns secret.

#### `mailtd pro webhooks delete <id>`
Delete a webhook.

#### `mailtd pro webhooks rotate <id>`
Rotate webhook secret. Returns new secret.

#### `mailtd pro webhooks deliveries <id>`
List recent webhook delivery attempts.

#### `mailtd pro tokens list`
List API tokens.

#### `mailtd pro tokens create <name>`
Create an API token. Secret shown only once.

#### `mailtd pro tokens delete <id>`
Revoke an API token.

### Utility

#### `mailtd doctor`
Health check: API connectivity, token validity, config location, detected AI agents.

## Global Flags

| Flag | Description |
|------|-------------|
| `--api <url>` | Override API base URL (default: `https://api.mail.td`) |
| `--token <token>` | Override bearer token for this invocation |
| `--json` | Force JSON output (auto-enabled in non-TTY) |

## Rate Limits

| Endpoint | Rate Limit |
|----------|------------|
| Authenticated endpoints | 20 requests per second per IP |
| Account creation | 8 requests per second per IP |
| Public endpoints | 8 requests per second per IP |

## Non-TTY Behavior

When stdout is not a terminal (piped, called by AI agent, CI/CD), output automatically switches to raw JSON. All commands return structured JSON responses from the API.

## Common Patterns

```bash
# Authenticate once, then create freely
mailtd auth login td_xxxxxxxx...
mailtd quick

# Script: create, wait, read
mailtd create testuser pass123
ID=$(mailtd wait --json | jq -r .id)
mailtd read $ID --json

# Watch inbox continuously
mailtd watch --json | while read line; do echo "$line" | jq .subject; done
```

## Error Format

All errors follow: `{"error": "error_code", "message": "Human-readable message"}`

Common error codes: `invalid_credentials`, `invalid_token`, `address_taken`, `not_found`, `payment_required`, `rate_limit_exceeded`
