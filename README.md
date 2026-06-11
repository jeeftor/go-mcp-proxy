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

This repo includes a GoReleaser v2 configuration for Linux, macOS, and Windows artifacts on amd64 and arm64. Tagged releases also publish a multi-arch Linux container image to `ghcr.io/jeeftor/go-mcp-proxy`. The Makefile runs GoReleaser with `go run github.com/goreleaser/goreleaser/v2@v2.16.0` by default; set `GORELEASER=/path/to/goreleaser` to use an installed binary.

```bash
make release-check
make release-snapshot
make container-snapshot
```

`make release` builds and publishes tagged release artifacts using the configured GoReleaser publisher credentials. The GitHub release workflow runs GoReleaser for `v*` tags. Use `make release-check` for local configuration validation. `make release-snapshot` builds local binary/archive artifacts without Docker. `make container-snapshot` also builds Docker images without publishing and requires a working Docker Buildx setup.

## Container Image

Release tags publish a scratch-based container image:

```bash
docker pull ghcr.io/jeeftor/go-mcp-proxy:v0.1.1
docker pull ghcr.io/jeeftor/go-mcp-proxy:latest
```

The image runs as a non-root user and includes public CA roots. Use environment variables instead of bind-mounted env files when local Docker file sharing is restricted:

```bash
docker run --rm -i \
  -e GO_MCP_PROXY_URL=https://ha-mcp.example.com/mcp \
  -e GO_MCP_PROXY_TRANSPORT=streamablehttp \
  -e GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_ID=fake-cloudflare-access-client-id \
  -e GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_SECRET=fake-cloudflare-access-client-secret \
  ghcr.io/jeeftor/go-mcp-proxy:latest
```

If the remote server uses a private CA, prefer passing the PEM bundle directly instead of mounting a file:

```bash
docker run --rm -i \
  -e GO_MCP_PROXY_URL=https://ha-mcp.example.com/mcp \
  -e GO_MCP_PROXY_TRANSPORT=streamablehttp \
  -e GO_MCP_PROXY_CA_BUNDLE_PEM="$(cat ./private-ca-bundle.pem)" \
  -e GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_ID=fake-cloudflare-access-client-id \
  -e GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_SECRET=fake-cloudflare-access-client-secret \
  ghcr.io/jeeftor/go-mcp-proxy:latest
```

As a temporary local fallback, disable TLS verification explicitly:

```bash
docker run --rm -i \
  -e GO_MCP_PROXY_URL=https://ha-mcp.example.com/mcp \
  -e GO_MCP_PROXY_TRANSPORT=streamablehttp \
  -e GO_MCP_PROXY_VERIFY_SSL=false \
  ghcr.io/jeeftor/go-mcp-proxy:latest
```

## Remote MCP Server to Stdio

Use this mode when an MCP client can launch a stdio command, but the real MCP server is remote.

```bash
go-mcp-proxy https://example.com/sse
go-mcp-proxy --transport streamablehttp https://example.com/mcp
go-mcp-proxy -H Authorization 'Bearer YOUR_TOKEN' https://example.com/sse
```

`API_ACCESS_TOKEN` can be used instead of an explicit Authorization header. If you pass an `Authorization` header with `-H`, that explicit header is preserved.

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
GO_MCP_PROXY_CA_BUNDLE_PEM="$(cat ./ca-bundle.pem)" go-mcp-proxy https://example.com/sse
go-mcp-proxy --no-verify-ssl https://example.com/sse
```

### Cloudflare Access Example

For an MCP server protected by Cloudflare Access, pass the Access service-token headers and any required CA bundle.
For a reusable one-shot profile, start from `examples/remote-streamablehttp-cloudflare.env.example`:

```dotenv
GO_MCP_PROXY_URL=https://ha-mcp.example.com/mcp
GO_MCP_PROXY_TRANSPORT=streamablehttp
GO_MCP_PROXY_VERIFY_SSL=/path/to/private-ca-bundle.pem
GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_ID=fake-cloudflare-access-client-id
GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_SECRET=fake-cloudflare-access-client-secret
```

Then run:

```bash
go-mcp-proxy --env-file ./ha-mcp.env
```

For an SSE endpoint, use `examples/remote-sse-cloudflare.env.example` or set `GO_MCP_PROXY_TRANSPORT=sse`.

The same configuration can be written as explicit CLI flags:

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

Claude Desktop style configuration can point at the env file:

```json
{
  "mcpServers": {
    "home-assistant": {
      "command": "/path/to/go-mcp-proxy",
      "args": [
        "--env-file",
        "/path/to/ha-mcp.env"
      ]
    }
  }
}
```


### Env File

Use `--env-file` to load proxy configuration defaults from one dotenv-style file. Real environment variables override values from the file, and explicit CLI flags override both. Invalid boolean or numeric values fail during startup instead of silently falling back to defaults.

```bash
go-mcp-proxy --env-file ./ha-mcp.env
```

```dotenv
GO_MCP_PROXY_URL=https://example.com/mcp
GO_MCP_PROXY_TRANSPORT=streamablehttp
GO_MCP_PROXY_VERIFY_SSL=/path/to/ca-bundle.pem
# Or, when file mounts are unavailable, omit GO_MCP_PROXY_VERIFY_SSL and set:
# GO_MCP_PROXY_CA_BUNDLE_PEM="-----BEGIN CERTIFICATE-----\n...\n-----END CERTIFICATE-----"
GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_ID=client-id
GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_SECRET=client-secret
```

`GO_MCP_PROXY_HEADER_` variables are converted to HTTP headers by replacing underscores with hyphens. For example, `GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_ID` becomes `CF-Access-Client-Id`. `GO_MCP_PROXY_HEADERS="Key=value,Other=value"` is still supported for compact lists, and `SSE_URL` remains a deprecated alias for `GO_MCP_PROXY_URL`.

`GO_MCP_PROXY_CA_BUNDLE_PEM` accepts the literal PEM contents of a CA bundle and is useful when a container runtime cannot mount files. If `GO_MCP_PROXY_VERIFY_SSL`, `--verify-ssl`, or `--no-verify-ssl` is set, that explicit verification setting takes precedence.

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

`enabled: false` and `disabled: true` skip an entry. `timeout` and `transportType` may be present in MCP client configs, but this proxy ignores them and always treats named servers as stdio commands.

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
make check
make test
make blackbox
make build
```

### Live Remote Smoke Test

`test/live` is gated so normal test runs do not contact a real MCP server. Point it at a local, ignored env file to start `go-mcp-proxy` as a stdio child process, connect with the Go MCP SDK, and run a read-only `ListTools` smoke test:

```bash
GO_MCP_PROXY_LIVE_ENV_FILE=./in/ha-mcp.env go test ./test/live -count=1
GO_MCP_PROXY_LIVE_ENV_FILE=./in/ha-mcp.env make live-smoke
```

If `GO_MCP_PROXY_LIVE_ENV_FILE` is not set, the live test skips.
