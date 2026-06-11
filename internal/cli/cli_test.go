package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
)

func TestWriteHelpMatchesMCPProxySurface(t *testing.T) {
	var help bytes.Buffer
	if err := WriteHelp(&help); err != nil {
		t.Fatalf("WriteHelp returned error: %v", err)
	}
	got := help.String()

	wantContains := []string{
		"usage:",
		"go-mcp-proxy [options] <remote-url>",
		"go-mcp-proxy [options] [--] <stdio-command> [args ...]",
		"go-mcp-proxy [options] --named-server NAME COMMAND_STRING",
		"Start the MCP proxy in one of two possible modes: as a client or a server.",
		"positional arguments:",
		"command_or_url        Command or URL to connect to.",
		"options:",
		"-h, --help            show this help message and exit",
		"--env-file FILE       Load proxy configuration defaults from a dotenv file.",
		"Remote MCP client options:",
		"-H, --headers KEY VALUE",
		"--transport {sse,streamablehttp}",
		"--verify-ssl [VALUE]",
		"stdio client options:",
		"args                  Any extra arguments to the command to spawn the default server.",
		"--pass-environment, --no-pass-environment",
		"--debug, --no-debug",
		"HTTP server options:",
		"--stateless, --no-stateless",
		"Examples:",
		"go-mcp-proxy --transport streamablehttp http://localhost:8080/mcp",
	}
	for _, want := range wantContains {
		if !strings.Contains(got, want) {
			t.Fatalf("help output missing %q:\n%s", want, got)
		}
	}

	if !strings.Contains(got, "--expose-header HEADER") {
		t.Fatalf("help output missing --expose-header from upstream mcp-proxy help:\n%s", got)
	}
}

func TestWriteHelpColorPreservesPlainHelpSurface(t *testing.T) {
	var plain bytes.Buffer
	if err := WriteHelp(&plain); err != nil {
		t.Fatalf("WriteHelp returned error: %v", err)
	}

	var colored bytes.Buffer
	if err := WriteHelpColor(&colored); err != nil {
		t.Fatalf("WriteHelpColor returned error: %v", err)
	}
	if !strings.Contains(colored.String(), "\x1b[") {
		t.Fatalf("colored help did not contain ANSI styling: %q", colored.String())
	}
	if got := stripANSI(colored.String()); got != plain.String() {
		t.Fatalf("stripped colored help differs from plain help\n--- got ---\n%s\n--- want ---\n%s", got, plain.String())
	}
}

func TestWriteHelpColorStylesColumnsSeparately(t *testing.T) {
	var colored bytes.Buffer
	if err := WriteHelpColor(&colored); err != nil {
		t.Fatalf("WriteHelpColor returned error: %v", err)
	}
	got := colored.String()

	wantFlagThenDescription := regexp.MustCompile(`(?m)^  \x1b\[[0-9;]*m--verify-ssl \[VALUE\]\x1b\[0m  \x1b\[[0-9;]*mControl SSL verification`)
	if !wantFlagThenDescription.MatchString(got) {
		t.Fatalf("--verify-ssl line does not style flag and description as separate columns:\n%s", got)
	}

	wantWrappedDescription := regexp.MustCompile(`(?m)^                        \x1b\[[0-9;]*mHeaders to pass to the remote MCP server\.`)
	if !wantWrappedDescription.MatchString(got) {
		t.Fatalf("wrapped description line is not styled as a description:\n%s", got)
	}

	wantArgumentThenDescription := regexp.MustCompile(`(?m)^  \x1b\[[0-9;]*mcommand_or_url\x1b\[0m {8}\x1b\[[0-9;]*mCommand or URL to connect to\.`)
	if !wantArgumentThenDescription.MatchString(got) {
		t.Fatalf("positional argument line does not style argument and description separately:\n%s", got)
	}
}

func stripANSI(value string) string {
	return regexp.MustCompile(`\x1b\[[0-9;]*m`).ReplaceAllString(value, "")
}

func TestParseUsesEnvFileBackedOptions(t *testing.T) {
	envFile := writeTestEnvFile(t, `
export GO_MCP_PROXY_HOST=127.0.0.2
GO_MCP_PROXY_TRANSPORT=streamablehttp
GO_MCP_PROXY_VERIFY_SSL=false
GO_MCP_PROXY_CLIENT_ID=file-client
GO_MCP_PROXY_CLIENT_SECRET=file-secret
GO_MCP_PROXY_TOKEN_URL=https://auth.example/token
GO_MCP_PROXY_HEADERS="CF-Access-Client-Id=file-id,CF-Access-Client-Secret=file-secret"
SSE_URL=https://example.com/mcp
`)

	opts, err := ParseArgs([]string{"--env-file", envFile})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Mode != ModeHTTPClient {
		t.Fatalf("Mode = %s, want %s", opts.Mode, ModeHTTPClient)
	}
	if opts.CommandOrURL != "https://example.com/mcp" {
		t.Fatalf("CommandOrURL = %q", opts.CommandOrURL)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want streamablehttp", opts.Transport)
	}
	if opts.VerifySSL != (proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}) {
		t.Fatalf("VerifySSL = %#v, want disabled", opts.VerifySSL)
	}
	if opts.ClientID != "file-client" || opts.ClientSecret != "file-secret" || opts.TokenURL != "https://auth.example/token" {
		t.Fatalf("OAuth options = (%q, %q, %q)", opts.ClientID, opts.ClientSecret, opts.TokenURL)
	}
	if opts.Server.BindHost != "127.0.0.2" {
		t.Fatalf("BindHost = %q, want dotenv export value", opts.Server.BindHost)
	}
	wantHeaders := map[string]string{
		"CF-Access-Client-Id":     "file-id",
		"CF-Access-Client-Secret": "file-secret",
	}
	if !reflect.DeepEqual(opts.Headers, wantHeaders) {
		t.Fatalf("Headers = %#v, want %#v", opts.Headers, wantHeaders)
	}
}

func TestParseUsesEnvFileProxyURL(t *testing.T) {
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_TRANSPORT=streamablehttp
GO_MCP_PROXY_URL=https://example.com/mcp
`)

	opts, err := ParseArgs([]string{"--env-file", envFile})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.CommandOrURL != "https://example.com/mcp" {
		t.Fatalf("CommandOrURL = %q, want GO_MCP_PROXY_URL", opts.CommandOrURL)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want streamablehttp", opts.Transport)
	}
}

func TestParseUsesEnvFileHeaderVariables(t *testing.T) {
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_URL=https://example.com/mcp
GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_ID=fake-client-id
GO_MCP_PROXY_HEADER_CF_ACCESS_CLIENT_SECRET=fake-client-secret
`)

	opts, err := ParseArgs([]string{"--env-file", envFile})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	wantHeaders := map[string]string{
		"CF-Access-Client-Id":     "fake-client-id",
		"CF-Access-Client-Secret": "fake-client-secret",
	}
	if !reflect.DeepEqual(opts.Headers, wantHeaders) {
		t.Fatalf("Headers = %#v, want %#v", opts.Headers, wantHeaders)
	}
}

func TestParseEnvFilePrecedence(t *testing.T) {
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_TRANSPORT=sse
GO_MCP_PROXY_PORT=8181
SSE_URL=https://file.example/sse
`)
	t.Setenv("GO_MCP_PROXY_PORT", "8282")

	opts, err := ParseArgs([]string{"--env-file", envFile, "--transport", "streamablehttp", "https://cli.example/mcp"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want CLI override streamablehttp", opts.Transport)
	}
	if opts.Server.Port != 8282 {
		t.Fatalf("Port = %d, want process env override 8282", opts.Server.Port)
	}
	if opts.CommandOrURL != "https://cli.example/mcp" {
		t.Fatalf("CommandOrURL = %q, want CLI positional override", opts.CommandOrURL)
	}
}

func TestParseUsesEnvFileFromEnvironment(t *testing.T) {
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_TRANSPORT=streamablehttp
SSE_URL=https://env-file.example/mcp
`)
	t.Setenv("GO_MCP_PROXY_ENV_FILE", envFile)

	opts, err := ParseArgs(nil)
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.CommandOrURL != "https://env-file.example/mcp" {
		t.Fatalf("CommandOrURL = %q", opts.CommandOrURL)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want streamablehttp", opts.Transport)
	}
}

func TestParseEnvFileBackedBooleansSurviveDefaultValues(t *testing.T) {
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_PASS_ENVIRONMENT=true
GO_MCP_PROXY_DEBUG=true
GO_MCP_PROXY_STATELESS=true
`)
	t.Setenv("GO_MCP_PROXY_TEST_ENV_FILE_BOOL", "from-process")

	opts, err := ParseArgs([]string{"--env-file", envFile, "uvx", "mcp-server-fetch"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if !opts.PassEnvironment {
		t.Fatal("PassEnvironment = false, want env-file value true")
	}
	if got := opts.DefaultServer.Env["GO_MCP_PROXY_TEST_ENV_FILE_BOOL"]; got != "from-process" {
		t.Fatalf("DefaultServer.Env[GO_MCP_PROXY_TEST_ENV_FILE_BOOL] = %q, want from-process", got)
	}
	if !opts.Debug || opts.Server.LogLevel != "DEBUG" {
		t.Fatalf("Debug/LogLevel = (%t, %q), want true/DEBUG", opts.Debug, opts.Server.LogLevel)
	}
	if !opts.Server.Stateless {
		t.Fatal("Server.Stateless = false, want env-file value true")
	}
}

func TestParseEnvFileMissingFileReturnsError(t *testing.T) {
	_, err := ParseArgs([]string{"--env-file", filepath.Join(t.TempDir(), "missing.env"), "https://example.com/sse"})
	if err == nil {
		t.Fatal("ParseArgs returned nil error, want missing env-file error")
	}
}

func TestParseEnvFileRejectsInvalidBooleans(t *testing.T) {
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_STATELESS=treu
`)

	_, err := ParseArgs([]string{"--env-file", envFile, "uvx", "mcp-server-fetch"})
	if err == nil {
		t.Fatal("ParseArgs returned nil error, want invalid boolean error")
	}
	if !strings.Contains(err.Error(), "GO_MCP_PROXY_STATELESS") {
		t.Fatalf("error = %v, want env key context", err)
	}
}

func writeTestEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proxy.env")
	if err := os.WriteFile(path, []byte(strings.TrimSpace(content)+"\n"), 0o600); err != nil {
		t.Fatalf("WriteFile returned error: %v", err)
	}
	return path
}

func TestParseClientModeOptions(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--verify-ssl", "false",
		"--transport", "streamablehttp",
		"-H", "CF-Access-Client-Id", "client-id",
		"-H", "CF-Access-Client-Secret", "client-secret",
		"https://example.com/mcp",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	if opts.Mode != ModeHTTPClient {
		t.Fatalf("Mode = %s, want %s; opts = %#v", opts.Mode, ModeHTTPClient, opts)
	}
	if opts.CommandOrURL != "https://example.com/mcp" {
		t.Fatalf("CommandOrURL = %q", opts.CommandOrURL)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want %s", opts.Transport, TransportStreamableHTTP)
	}
	if opts.VerifySSL != (proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}) {
		t.Fatalf("VerifySSL = %#v", opts.VerifySSL)
	}
	wantHeaders := map[string]string{
		"CF-Access-Client-Id":     "client-id",
		"CF-Access-Client-Secret": "client-secret",
	}
	if !reflect.DeepEqual(opts.Headers, wantHeaders) {
		t.Fatalf("Headers = %#v, want %#v", opts.Headers, wantHeaders)
	}
}

func TestParseUsesEnvBackedScalarOptions(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_TRANSPORT", "streamablehttp")
	t.Setenv("GO_MCP_PROXY_CLIENT_ID", "client-id")
	t.Setenv("GO_MCP_PROXY_CLIENT_SECRET", "client-secret")
	t.Setenv("GO_MCP_PROXY_TOKEN_URL", "https://auth.example/token")
	t.Setenv("GO_MCP_PROXY_VERIFY_SSL", "false")

	opts, err := ParseArgs([]string{"https://example.com/mcp"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want %s", opts.Transport, TransportStreamableHTTP)
	}
	if opts.ClientID != "client-id" || opts.ClientSecret != "client-secret" || opts.TokenURL != "https://auth.example/token" {
		t.Fatalf("OAuth options = (%q, %q, %q)", opts.ClientID, opts.ClientSecret, opts.TokenURL)
	}
	if opts.VerifySSL != (proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}) {
		t.Fatalf("VerifySSL = %#v, want disabled", opts.VerifySSL)
	}
}

func TestParseUsesEnvBackedInlineCABundlePEM(t *testing.T) {
	const caBundlePEM = "-----BEGIN CERTIFICATE-----\nfake\n-----END CERTIFICATE-----"
	t.Setenv("GO_MCP_PROXY_CA_BUNDLE_PEM", caBundlePEM)

	opts, err := ParseArgs([]string{"https://example.com/mcp"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	want := proxyconfig.VerifySSL{
		Mode:        proxyconfig.VerifySSLCABundlePEM,
		CABundlePEM: caBundlePEM,
	}
	if opts.VerifySSL != want {
		t.Fatalf("VerifySSL = %#v, want %#v", opts.VerifySSL, want)
	}
}

func TestParseUsesEnvFileInlineCABundlePEM(t *testing.T) {
	const caBundlePEM = "-----BEGIN CERTIFICATE-----\\nfake\\n-----END CERTIFICATE-----"
	envFile := writeTestEnvFile(t, `
GO_MCP_PROXY_URL=https://example.com/mcp
GO_MCP_PROXY_CA_BUNDLE_PEM="`+caBundlePEM+`"
`)

	opts, err := ParseArgs([]string{"--env-file", envFile})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	want := proxyconfig.VerifySSL{
		Mode:        proxyconfig.VerifySSLCABundlePEM,
		CABundlePEM: "-----BEGIN CERTIFICATE-----\nfake\n-----END CERTIFICATE-----",
	}
	if opts.VerifySSL != want {
		t.Fatalf("VerifySSL = %#v, want %#v", opts.VerifySSL, want)
	}
}

func TestParseExplicitNoVerifyOverridesInlineCABundlePEM(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_CA_BUNDLE_PEM", "-----BEGIN CERTIFICATE-----\nfake\n-----END CERTIFICATE-----")

	opts, err := ParseArgs([]string{"--no-verify-ssl", "https://example.com/mcp"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.VerifySSL != (proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}) {
		t.Fatalf("VerifySSL = %#v, want disabled", opts.VerifySSL)
	}
}

func TestParseUsesEnvBackedServerOptions(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_HOST", "0.0.0.0")
	t.Setenv("GO_MCP_PROXY_PORT", "8181")
	t.Setenv("GO_MCP_PROXY_STATELESS", "true")
	t.Setenv("GO_MCP_PROXY_LOG_LEVEL", "WARNING")
	t.Setenv("GO_MCP_PROXY_PASS_ENVIRONMENT", "true")
	t.Setenv("GO_MCP_PROXY_ENV", "KEY=VALUE")
	t.Setenv("GO_MCP_PROXY_ALLOW_ORIGIN", "https://one.example,https://two.example")
	t.Setenv("GO_MCP_PROXY_HEADERS", "X-Test=value")
	t.Setenv("GO_MCP_PROXY_EXPOSE_HEADER", "Expose-One,Expose-Two")

	opts, err := ParseArgs([]string{"uvx", "mcp-server-fetch"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Server.BindHost != "0.0.0.0" || opts.Server.Port != 8181 {
		t.Fatalf("server bind = %s:%d, want 0.0.0.0:8181", opts.Server.BindHost, opts.Server.Port)
	}
	if !opts.Server.Stateless {
		t.Fatal("Server.Stateless = false, want true")
	}
	if opts.Server.LogLevel != "WARNING" {
		t.Fatalf("LogLevel = %q, want WARNING", opts.Server.LogLevel)
	}
	if got := opts.DefaultServer.Env["KEY"]; got != "VALUE" {
		t.Fatalf("DefaultServer.Env[KEY] = %q, want VALUE", got)
	}
	wantOrigins := []string{"https://one.example", "https://two.example"}
	if !reflect.DeepEqual(opts.Server.AllowOrigins, wantOrigins) {
		t.Fatalf("AllowOrigins = %#v, want %#v", opts.Server.AllowOrigins, wantOrigins)
	}
	if got := opts.Headers["X-Test"]; got != "value" {
		t.Fatalf("Headers[X-Test] = %q, want value", got)
	}
	wantExpose := []string{"Expose-One", "Expose-Two"}
	if !reflect.DeepEqual(opts.Server.ExposeHeaders, wantExpose) {
		t.Fatalf("ExposeHeaders = %#v, want %#v", opts.Server.ExposeHeaders, wantExpose)
	}
}

func TestParseFlagsOverrideEnvBackedOptions(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_TRANSPORT", "sse")
	t.Setenv("GO_MCP_PROXY_PORT", "8181")

	opts, err := ParseArgs([]string{"--transport", "streamablehttp", "--port", "9090", "https://example.com/mcp"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Transport != TransportStreamableHTTP {
		t.Fatalf("Transport = %s, want CLI value streamablehttp", opts.Transport)
	}
	if opts.Server.Port != 9090 {
		t.Fatalf("Port = %d, want CLI value 9090", opts.Server.Port)
	}
}

func TestParseNoVerifyAlias(t *testing.T) {
	opts, err := ParseArgs([]string{"--no-verify-ssl", "https://example.com/sse"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.VerifySSL != (proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}) {
		t.Fatalf("VerifySSL = %#v", opts.VerifySSL)
	}
}

func TestParseRejectsUnsupportedTransport(t *testing.T) {
	_, err := ParseArgs([]string{"--transport", "websocket", "https://example.com/sse"})
	if err == nil {
		t.Fatal("ParseArgs returned nil error, want unsupported transport error")
	}
}

func TestParseRejectsUnsupportedLogLevel(t *testing.T) {
	_, err := ParseArgs([]string{"--log-level", "TRACE", "uvx", "mcp-server-fetch"})
	if err == nil {
		t.Fatal("ParseArgs returned nil error, want unsupported log level error")
	}
}

func TestParseServerModeOptions(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--port", "8080",
		"--host", "0.0.0.0",
		"--allow-origin", "https://example.com",
		"--allow-origin", "http://localhost:3000",
		"--expose-header", "Header-One",
		"--expose-header", "Header-Two",
		"--stateless",
		"-e", "KEY", "VALUE",
		"--cwd", "/tmp/server",
		"--",
		"uvx",
		"mcp-server-fetch",
		"--timeout", "10",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	if opts.Mode != ModeStdioServer {
		t.Fatalf("Mode = %s, want %s", opts.Mode, ModeStdioServer)
	}
	if opts.DefaultServer.Command != "uvx" {
		t.Fatalf("DefaultServer.Command = %q", opts.DefaultServer.Command)
	}
	wantArgs := []string{"mcp-server-fetch", "--timeout", "10"}
	if !reflect.DeepEqual(opts.DefaultServer.Args, wantArgs) {
		t.Fatalf("DefaultServer.Args = %#v, want %#v", opts.DefaultServer.Args, wantArgs)
	}
	if opts.DefaultServer.CWD != "/tmp/server" {
		t.Fatalf("DefaultServer.CWD = %q", opts.DefaultServer.CWD)
	}
	if got := opts.DefaultServer.Env["KEY"]; got != "VALUE" {
		t.Fatalf("DefaultServer.Env[KEY] = %q", got)
	}
	if opts.Server.Port != 8080 || opts.Server.BindHost != "0.0.0.0" {
		t.Fatalf("Server bind = %s:%d", opts.Server.BindHost, opts.Server.Port)
	}
	if !opts.Server.Stateless {
		t.Fatal("Server.Stateless = false, want true")
	}
	wantOrigins := []string{"https://example.com", "http://localhost:3000"}
	if !reflect.DeepEqual(opts.Server.AllowOrigins, wantOrigins) {
		t.Fatalf("AllowOrigins = %#v, want %#v", opts.Server.AllowOrigins, wantOrigins)
	}
	wantExpose := []string{"Header-One", "Header-Two"}
	if !reflect.DeepEqual(opts.Server.ExposeHeaders, wantExpose) {
		t.Fatalf("ExposeHeaders = %#v, want %#v", opts.Server.ExposeHeaders, wantExpose)
	}
}

func TestParseServerModeDefaultExposeHeader(t *testing.T) {
	opts, err := ParseArgs([]string{"uvx", "mcp-server-fetch"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	want := []string{proxyconfig.DefaultExposeHeader}
	if !reflect.DeepEqual(opts.Server.ExposeHeaders, want) {
		t.Fatalf("ExposeHeaders = %#v, want %#v", opts.Server.ExposeHeaders, want)
	}
}

func TestParseAllowOriginAcceptsMultipleValuesPerFlag(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--allow-origin", "https://example.com", "http://localhost:3000",
		"--",
		"uvx", "mcp-server-fetch",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	want := []string{"https://example.com", "http://localhost:3000"}
	if !reflect.DeepEqual(opts.Server.AllowOrigins, want) {
		t.Fatalf("AllowOrigins = %#v, want %#v", opts.Server.AllowOrigins, want)
	}
}

func TestParseBooleanOptionalNoFlags(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_TEST_ENV", "from-process")

	opts, err := ParseArgs([]string{
		"--pass-environment",
		"--no-pass-environment",
		"--debug",
		"--no-debug",
		"--stateless",
		"--no-stateless",
		"uvx",
		"mcp-server-fetch",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	if _, ok := opts.DefaultServer.Env["GO_MCP_PROXY_TEST_ENV"]; ok {
		t.Fatal("DefaultServer.Env includes process environment; want --no-pass-environment to disable pass-through")
	}
	if opts.Server.LogLevel != "INFO" {
		t.Fatalf("LogLevel = %q, want INFO", opts.Server.LogLevel)
	}
	if opts.Server.Stateless {
		t.Fatal("Server.Stateless = true, want false")
	}
}

func TestParseBooleanOptionalLastFlagWins(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--no-stateless",
		"--stateless",
		"--no-debug",
		"--debug",
		"uvx",
		"mcp-server-fetch",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	if !opts.Server.Stateless {
		t.Fatal("Server.Stateless = false, want true")
	}
	if opts.Server.LogLevel != "DEBUG" {
		t.Fatalf("LogLevel = %q, want DEBUG", opts.Server.LogLevel)
	}
}

func TestParseEnvDoesNotApplyToCLINamedServers(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--named-server", "fetch", "echo hi",
		"-e", "KEY", "VALUE",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	if value, ok := opts.NamedServers["fetch"].Env["KEY"]; ok {
		t.Fatalf("NamedServers[fetch].Env[KEY] = %q, want absent", value)
	}
}

func TestParseDoesNotNormalizeCommandArgsAfterDelimiter(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--port", "8080",
		"--",
		"uvx",
		"tool",
		"-e",
		"KEY",
		"VALUE",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	want := []string{"tool", "-e", "KEY", "VALUE"}
	if !reflect.DeepEqual(opts.DefaultServer.Args, want) {
		t.Fatalf("DefaultServer.Args = %#v, want %#v", opts.DefaultServer.Args, want)
	}
}

func TestParseRejectsMalformedPairFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--headers=Authorization", "https://example.com/sse"},
		{"-H", "Authorization", "--transport", "sse", "https://example.com/sse"},
		{"-e", "KEY", "--port", "8080", "uvx"},
	} {
		if _, err := ParseArgs(args); err == nil {
			t.Fatalf("ParseArgs(%#v) returned nil error, want malformed pair error", args)
		}
	}
}

func TestParseRejectsInvalidNamedServerNames(t *testing.T) {
	for _, name := range []string{"default", "bad/name"} {
		t.Run(name, func(t *testing.T) {
			_, err := ParseArgs([]string{"--named-server", name, "uvx mcp-server-fetch"})
			if err == nil {
				t.Fatal("ParseArgs returned nil error, want invalid named server name error")
			}
		})
	}
}

func TestParseNamedServerConfigSuppressesCLINamedServers(t *testing.T) {
	opts, err := ParseArgs([]string{
		"--named-server", "fetch", "uvx mcp-server-fetch",
		"--named-server-config", "/tmp/servers.json",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}

	if opts.NamedServerConfig != "/tmp/servers.json" {
		t.Fatalf("NamedServerConfig = %q", opts.NamedServerConfig)
	}
	if len(opts.NamedServers) != 0 {
		t.Fatalf("NamedServers = %#v, want none when config file is present", opts.NamedServers)
	}
}

func TestParseRequiresAURLCommandOrNamedServer(t *testing.T) {
	_, err := ParseArgs(nil)
	if err == nil {
		t.Fatal("ParseArgs returned nil error")
	}
}

func TestParseUsesDeprecatedSSEURLEnv(t *testing.T) {
	t.Setenv("SSE_URL", "https://example.com/sse")

	opts, err := ParseArgs(nil)
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Mode != ModeHTTPClient {
		t.Fatalf("Mode = %s, want %s", opts.Mode, ModeHTTPClient)
	}
	if opts.CommandOrURL != "https://example.com/sse" {
		t.Fatalf("CommandOrURL = %q", opts.CommandOrURL)
	}
}

func TestParseUsesAPIAccessTokenEnv(t *testing.T) {
	t.Setenv("API_ACCESS_TOKEN", "token-value")

	opts, err := ParseArgs([]string{"https://example.com/sse"})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Headers["Authorization"] != "Bearer token-value" {
		t.Fatalf("Authorization = %q", opts.Headers["Authorization"])
	}
}

func TestParseExplicitAuthorizationHeaderOverridesAPIAccessTokenEnv(t *testing.T) {
	t.Setenv("API_ACCESS_TOKEN", "token-value")

	opts, err := ParseArgs([]string{
		"-H", "Authorization", "Bearer cli-token",
		"https://example.com/sse",
	})
	if err != nil {
		t.Fatalf("ParseArgs returned error: %v", err)
	}
	if opts.Headers["Authorization"] != "Bearer cli-token" {
		t.Fatalf("Authorization = %q, want explicit CLI header", opts.Headers["Authorization"])
	}
}

func TestParseRejectsInvalidEnvBackedNumericOptions(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
	}{
		{name: "port", key: "GO_MCP_PROXY_PORT"},
		{name: "sse-port", key: "GO_MCP_PROXY_SSE_PORT"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(tc.key, "not-a-number")

			_, err := ParseArgs([]string{"uvx", "mcp-server-fetch"})
			if err == nil {
				t.Fatal("ParseArgs returned nil error, want invalid numeric option error")
			}
			if !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("error = %v, want env key context %s", err, tc.key)
			}
		})
	}
}
