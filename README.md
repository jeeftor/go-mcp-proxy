# go-mcp-proxy

`go-mcp-proxy` is a Go port of `mcp-proxy` 0.12.0. It switches MCP servers between stdio, SSE, and Streamable HTTP transports.

There are two operating modes:

- stdio client to remote SSE or Streamable HTTP MCP server
- local SSE and Streamable HTTP server to a spawned stdio MCP server

## Build

```bash
make build
go run main.go --help
./bin/go-mcp-proxy --help
```

## Release Builds

This repo includes a GoReleaser v2 configuration for Linux, macOS, and Windows artifacts on amd64 and arm64. The Makefile runs GoReleaser with `go run github.com/goreleaser/goreleaser/v2@v2.16.0` by default; set `GORELEASER=/path/to/goreleaser` to use an installed binary.

```bash
make release-check
make release-snapshot
```

`make release` builds tagged release artifacts. SCM publishing is disabled in `.goreleaser.yaml` because this local repository does not have a remote configured yet. Remove `release.disable: true` and configure a GitHub, GitLab, or Gitea remote before publishing releases.

## Remote MCP Server to Stdio

Use this mode when an MCP client can launch a stdio command, but the real MCP server is remote.

```bash
go-mcp-proxy https://example.com/sse
go-mcp-proxy --transport streamablehttp https://example.com/mcp
go-mcp-proxy -H Authorization 'Bearer YOUR_TOKEN' https://example.com/sse
```

`API_ACCESS_TOKEN` can be used instead of an explicit Authorization header:

```bash
API_ACCESS_TOKEN=YOUR_TOKEN go-mcp-proxy https://example.com/sse
```

OAuth2 client credentials are supported when all three OAuth flags are present:

```bash
go-mcp-proxy \
  --client-id "$CLIENT_ID" \
  --client-secret "$CLIENT_SECRET" \
  --token-url "$TOKEN_URL" \
  https://example.com/sse
```

TLS verification defaults to the system trust store. Use a PEM bundle to add private CA roots to the system trust pool, or disable verification only as a temporary local fallback:

```bash
go-mcp-proxy --verify-ssl /path/to/ca-bundle.pem https://example.com/sse
go-mcp-proxy --no-verify-ssl https://example.com/sse
```

### Cloudflare Access Example

For an MCP server protected by Cloudflare Access, pass the Access service-token headers and any required CA bundle:

```bash
: "${HA_MCP_URL:?HA_MCP_URL is required}"
: "${HA_MCP_CF_CLIENT_ID:?HA_MCP_CF_CLIENT_ID is required}"
: "${HA_MCP_CF_CLIENT_SECRET:?HA_MCP_CF_CLIENT_SECRET is required}"
: "${HA_MCP_CA_BUNDLE:?HA_MCP_CA_BUNDLE is required}"

go-mcp-proxy \
  --transport streamablehttp \
  --verify-ssl "$HA_MCP_CA_BUNDLE" \
  -H CF-Access-Client-Id "$HA_MCP_CF_CLIENT_ID" \
  -H CF-Access-Client-Secret "$HA_MCP_CF_CLIENT_SECRET" \
  "$HA_MCP_URL"
```

For an SSE endpoint, omit `--transport streamablehttp` or set `--transport sse`.

Claude Desktop style configuration:

```json
{
  "mcpServers": {
    "home-assistant": {
      "command": "/path/to/go-mcp-proxy",
      "args": [
        "--transport",
        "streamablehttp",
        "--verify-ssl",
        "/path/to/ca-bundle.pem",
        "-H",
        "CF-Access-Client-Id",
        "client-id",
        "-H",
        "CF-Access-Client-Secret",
        "client-secret",
        "https://example.com/mcp"
      ]
    }
  }
}
```


### Env File

Use `--env-file` to load proxy configuration defaults from one dotenv-style file. Real environment variables override values from the file, and explicit CLI flags override both.

```bash
go-mcp-proxy --env-file ./ha-mcp.env
```

```dotenv
GO_MCP_PROXY_TRANSPORT=streamablehttp
GO_MCP_PROXY_VERIFY_SSL=/path/to/ca-bundle.pem
GO_MCP_PROXY_HEADERS="CF-Access-Client-Id=client-id,CF-Access-Client-Secret=client-secret"
SSE_URL=https://example.com/mcp
```

You can also point at the file with `GO_MCP_PROXY_ENV_FILE=/path/to/file.env`.

## Stdio MCP Server to HTTP

Use this mode to expose a local stdio MCP server over SSE and Streamable HTTP.

```bash
go-mcp-proxy --port 8080 uvx mcp-server-fetch
go-mcp-proxy --host 0.0.0.0 --port 8080 -- uvx mcp-server-fetch --timeout 10
go-mcp-proxy --port 8080 --allow-origin='*' --expose-header Custom-Header uvx mcp-server-fetch
```

The default server is exposed at:

- `http://127.0.0.1:8080/sse`
- `http://127.0.0.1:8080/messages/`
- `http://127.0.0.1:8080/mcp`
- `http://127.0.0.1:8080/mcp/`
- `http://127.0.0.1:8080/status`

`--port 0` selects a random available port and logs the resolved address.

### Environment and Working Directory

```bash
go-mcp-proxy -e KEY VALUE --cwd /path/to/server uvx mcp-server-fetch
go-mcp-proxy --pass-environment uvx mcp-server-fetch
```

`--env` applies to the default stdio server. Named servers inherit the proxy process environment only when `--pass-environment` is set.

## Named Servers

Named stdio servers are mounted under `/servers/<name>/`.

```bash
go-mcp-proxy \
  --port 8080 \
  --named-server fetch 'uvx mcp-server-fetch' \
  --named-server github 'npx -y @modelcontextprotocol/server-github'
```

Named server endpoints:

- `http://127.0.0.1:8080/servers/fetch/sse`
- `http://127.0.0.1:8080/servers/fetch/messages/`
- `http://127.0.0.1:8080/servers/fetch/mcp`
- `http://127.0.0.1:8080/servers/fetch/mcp/`

You can also load named servers from a JSON MCP client configuration:

```bash
go-mcp-proxy --port 8080 --named-server-config ./servers.json
```

```json
{
  "mcpServers": {
    "fetch": {
      "command": "uvx",
      "args": ["mcp-server-fetch"],
      "enabled": true
    },
    "github": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-github"],
      "env": {
        "GITHUB_PERSONAL_ACCESS_TOKEN": "token"
      }
    }
  }
}
```

`enabled: false` skips an entry. `timeout` and `transportType` may be present in MCP client configs, but this proxy ignores them and always treats named servers as stdio commands.

## Options

```text
go-mcp-proxy [command_or_url] [args...]

Client options:
  -H, --headers KEY VALUE
  --transport sse|streamablehttp
  --client-id CLIENT_ID
  --client-secret CLIENT_SECRET
  --token-url TOKEN_URL
  --verify-ssl [true|false|PEM_PATH]
  --no-verify-ssl

Stdio server options:
  -e, --env KEY VALUE
  --cwd CWD
  --env-file FILE
  --pass-environment
  --no-pass-environment
  --named-server NAME COMMAND_STRING
  --named-server-config FILE_PATH

HTTP server options:
  --port PORT
  --host HOST
  --stateless
  --no-stateless
  --sse-port PORT
  --sse-host HOST
  --allow-origin ORIGIN [ORIGIN ...]
  --expose-header HEADER

Logging:
  --log-level DEBUG|INFO|WARNING|ERROR|CRITICAL
  --debug
  --no-debug
```

`--sse-port` and `--sse-host` are deprecated aliases for `--port` and `--host`.

## Verification

```bash
make test
make blackbox
make build
```
