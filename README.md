# mailtd

[![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Developer-friendly CLI for [Mail.td](https://mail.td) — developer email platform with REST API, WebSocket, and MCP support.

## Features

- **Instant inboxes** — create a random email in one command
- **Real-time** — watch for new emails via WebSocket
- **AI-native** — built-in MCP server for Claude Code, Cursor, and other AI tools
- **Pro support** — custom domains, webhooks, API tokens
- **Free & Pro** — free users get PoW-based access, Pro users skip with API token
- **Scriptable** — auto JSON output in non-TTY, pipe-friendly

## Installation

### Homebrew (macOS / Linux)

```bash
brew install mailtd/tap/mailtd
```

### Go

```bash
go install github.com/mailtd/mailtd-cli@latest
```

### Shell (macOS / Linux)

```bash
curl -fsSL https://raw.githubusercontent.com/mailtd/mailtd-cli/main/install.sh | sh
```

### Binary

Download from [GitHub Releases](https://github.com/mailtd/mailtd-cli/releases).

## Update

### Homebrew

```bash
brew upgrade mailtd
```

### Go

```bash
go install github.com/mailtd/mailtd-cli@latest
```

### Shell

```bash
curl -fsSL https://raw.githubusercontent.com/mailtd/mailtd-cli/main/install.sh | sh
```

## Quick Start

```bash
# Create a random email instantly (free users solve PoW automatically)
mailtd quick

# Wait for the first email to arrive
mailtd wait

# Read it
mailtd read <message-id>
```

### Pro Users

```bash
# Authenticate with a Pro API token (created at https://mail.td/pro/dashboard)
mailtd auth login tm_pro_xxxxxxxx...

# Create emails without PoW, supports custom domains
mailtd quick
mailtd create user@custom.com
```

## Commands

| Command | Description |
|---------|-------------|
| `mailtd quick` | Create a random email instantly |
| `mailtd create <addr> [pw]` | Create a specific email address |
| `mailtd login <addr> [pw]` | Sign in to an existing mailbox |
| `mailtd inbox` | List messages |
| `mailtd read [id]` | Read a message |
| `mailtd wait` | Wait for the next email |
| `mailtd watch` | Watch for emails in real-time |
| `mailtd domains` | List available domains |
| `mailtd accounts` | Manage saved mailboxes |
| `mailtd doctor` | Health check |

<details>
<summary><strong>Pro commands</strong></summary>

| Command | Description |
|---------|-------------|
| `auth login <token>` | Authenticate with Pro API token |
| `auth logout` | Remove saved Pro token |
| `pro me` | Show Pro account info |
| `pro accounts list` | List Pro mailboxes |
| `pro domains add <domain>` | Add a custom domain |
| `pro domains verify <id>` | Verify domain DNS |
| `pro webhooks create <url>` | Create a webhook |
| `pro tokens create <name>` | Create an API token |

</details>

## MCP Server

Run `mailtd` as an [MCP](https://modelcontextprotocol.io) server so AI tools can manage emails directly:

```bash
mailtd mcp
```

### Claude Code

Add to `.claude/settings.json`:

```json
{
  "mcpServers": {
    "mailtd": {
      "command": "mailtd",
      "args": ["mcp"]
    }
  }
}
```

### Cursor

Add to `.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "mailtd": {
      "command": "mailtd",
      "args": ["mcp"]
    }
  }
}
```

12 tools are exposed: `list_domains`, `create_account`, `quick_account`, `login`, `whoami`, `inbox`, `read_message`, `delete_message`, `delete_account`, `wait_for_email`, `list_accounts`, `switch_account`.

## Environment Variables

| Variable | Description |
|----------|-------------|
| `MAILTD_API` | Override API base URL |
| `MAILTD_TOKEN` | Override bearer token |

## Global Flags

| Flag | Description |
|------|-------------|
| `--api <url>` | Override API base URL (default: `https://api.mail.td`) |
| `--token <token>` | Override bearer token |
| `--account <id>` | Override account ID |
| `--json` | Force JSON output |

## Exit Codes

| Code | Meaning |
|------|---------|
| `0` | Success |
| `1` | Error |
| `2` | Timeout |

## Documentation

- API docs: [docs.mail.td](https://docs.mail.td)
- SDKs: [Node.js](https://github.com/mailtd/mailtd-node) · [Python](https://github.com/mailtd/mailtd-python) · [Go](https://github.com/mailtd/mailtd-go)

## License

MIT
