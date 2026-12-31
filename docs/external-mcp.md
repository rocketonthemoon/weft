# External MCP Server

Weft includes an **opt-in** MCP server so terminal and editor agents (Claude Code, Codex, Cursor) can inspect the live app preview and receive design-mode feedback.

It is **off by default** and binds strictly to loopback (`127.0.0.1:29417`). Non-loopback binds and Tailscale Funnel requests are refused.

## Security Model

- **Loopback-only listener**: default `127.0.0.1:29417`; arbitrary network binds (`0.0.0.0`, `[::]`, LAN IPs) are rejected.
- **Owner-only bearer token**: stored in `<state>/external-mcp-token` with mode `0600`, checked with constant-time comparison (`crypto/subtle`). Rotating the token immediately invalidates the old token and cancels in-flight calls made with it.
- **Strict `Host` header validation**: allows only the bound loopback host/port or an explicitly configured Tailscale hostname (`*.ts.net` via Tailscale Serve, never Funnel). Browser `Origin` and `Sec-Fetch-Site` headers are rejected.
- **Strict read/feedback tool allowlist**: exposes **no** shell, git, or file-write tools.

## Exposed Tools

| Tool | Purpose |
| --- | --- |
| `page_read` | Read text, links, buttons, and fields of an open app page. |
| `page_picture` | Take a PNG screenshot of an open app page (`viewport`, `fullPage`, `element`, `scale`). |
| `page_audit` | Run layout, image, accessibility, and contrast checks on an open app page. |
| `selection_get` | Return currently picked design-mode elements/areas with pick IDs. |
| `feedback_wait` | Wait for the next design-mode submission (unique server-side wait IDs; safe for concurrent agents). |
| `resolve_picks` | Mark addressed pick IDs as resolved. |

## Enabling & Connecting

Open **Settings → Remote → External MCP server**, toggle it on, and copy the snippet for your client (replace `<token>` with the token shown there).

### Claude Code

```sh
claude mcp add --transport http weft http://127.0.0.1:29417/mcp \
  --header "Authorization: Bearer <token>"
```

### Codex (`~/.codex/config.toml`)

```toml
[mcp_servers.weft]
url = "http://127.0.0.1:29417/mcp"
http_headers = { Authorization = "Bearer <token>" }
```

### Cursor (`.cursor/mcp.json`)

```json
{
  "mcpServers": {
    "weft": {
      "url": "http://127.0.0.1:29417/mcp",
      "headers": {
        "Authorization": "Bearer <token>"
      }
    }
  }
}
```
