# mailtd-cli

Mail.td CLI — Developer Email Testing Platform. Instant test inboxes with REST API, WebSocket, and Webhook support.

## Installation

```bash
# From source
go install github.com/mailtd/mailtd-cli@latest

# Or download binary from GitHub Releases
```

## Authentication

Tokens are stored in `~/.config/mailtd/config.json`. Two authentication modes:

### Free Users (no login required)
Free users can create mailboxes directly — the CLI automatically solves a proof-of-work (PoW) challenge before creating the account.

```bash
mailtd create user@mail.td mypassword    # solves PoW automatically
mailtd quick                              # random address, solves PoW automatically
mailtd login user@mail.td mypassword      # sign in to existing mailbox (no PoW needed)
```

### Pro Users (API token)
Pro users authenticate with a long-lived API token (`tm_pro_...`), created in the [Pro dashboard](https://mail.td/pro/dashboard) or via the API. Pro users skip PoW entirely.

```bash
mailtd auth login tm_pro_xxxxxxxx...      # save Pro API token
mailtd create user@custom.com mypassword  # no PoW, supports custom domains
mailtd quick                              # no PoW
```

## Commands

### Mailbox Operations

#### `mailtd domains`
List available email domains.
- Output: domain names, marks default domain
- No auth required

#### `mailtd create <address> [password]`
Create a new email address.
- `address`: full email (e.g. `user@mail.td`)
- `password`: mailbox password (prompted if omitted)
- Free users: automatically solves PoW challenge before creating
- Pro users: skips PoW, supports custom domains
- Auto-saves token to config
- Errors: `address_taken` (409), `invalid_address` (400), `proof of work required` (400)

#### `mailtd login <address> [password]`
Sign in to an existing mailbox.
- No PoW required (login never needs PoW)
- Auto-saves token to config
- Errors: `invalid_credentials` (401)

#### `mailtd quick`
Create a random email address instantly.
- Picks default domain, generates random local part and password
- Free users: solves PoW automatically
- Pro users: skips PoW
- Prints address and password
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

### Pro Authentication

#### `mailtd auth login <api-token>`
Authenticate with a Pro API token (`tm_pro_...`). Verifies the token against the API and saves it.
- Create tokens at https://mail.td/pro/dashboard
- Token must start with `tm_pro_`

#### `mailtd auth logout`
Remove saved Pro API token.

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

| User Type | Endpoint | Rate Limit |
|-----------|----------|------------|
| Free | `POST /api/accounts` (create mailbox) | 1 per 8 seconds per IP + PoW |
| Free | Authenticated endpoints | 8 requests per second per IP |
| Pro | Authenticated endpoints | 20 requests per second per IP |
| Public | Unauthenticated endpoints | 8 requests per second per IP |

**Important for AI agents:** When creating free mailboxes, the PoW solve time acts as natural rate limiting. Reading messages, listing inbox, and WebSocket connections are not affected by the creation rate limit.

## Non-TTY Behavior

When stdout is not a terminal (piped, called by AI agent, CI/CD), output automatically switches to raw JSON. All commands return structured JSON responses from the API.

## Common Patterns

```bash
# Free user: create and wait for email
mailtd quick
mailtd wait

# Pro user: authenticate once, then create freely
mailtd auth login tm_pro_xxxxxxxx...
mailtd quick

# Script: create, wait, read
mailtd create test@mail.td pass123
ID=$(mailtd wait --json | jq -r .id)
mailtd read $ID --json

# Watch inbox continuously
mailtd watch --json | while read line; do echo "$line" | jq .subject; done
```

## Error Format

All errors follow: `{"error": "error_code", "message": "Human-readable message"}`

Common error codes: `invalid_credentials`, `invalid_token`, `address_taken`, `not_found`, `payment_required`, `proof of work required`, `rate_limit_exceeded`
