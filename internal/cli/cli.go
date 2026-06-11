package cli

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
	"github.com/joho/godotenv"
	"github.com/muesli/termenv"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

func WriteHelp(w io.Writer) error {
	_, err := io.WriteString(w, helpText)
	return err
}

func WriteHelpColor(w io.Writer) error {
	_, err := io.WriteString(w, colorizeHelp(helpText))
	return err
}

const helpText = `usage:
  go-mcp-proxy [options] <remote-url>
  go-mcp-proxy [options] [--] <stdio-command> [args ...]
  go-mcp-proxy [options] --named-server NAME COMMAND_STRING
  go-mcp-proxy --help
  go-mcp-proxy --version

Start the MCP proxy in one of two possible modes: as a client or a server.

positional arguments:
  command_or_url        Command or URL to connect to. When a URL, will run an SSE/StreamableHTTP client. Otherwise, if --named-server is not used, this will be the command for the default stdio client. If --named-server is used, this argument is ignored for stdio mode unless no default server is desired. See corresponding options for more details.

options:
  -h, --help            show this help message and exit
  --version             Show the version and exit
  --env-file FILE       Load proxy configuration defaults from a dotenv file. Process environment and CLI flags take precedence.

Remote MCP client options:
  -H, --headers KEY VALUE
                        Headers to pass to the remote MCP server. Can be used multiple times.
  --transport {sse,streamablehttp}
                        The transport to use for the client. Default is SSE.
  --client-id CLIENT_ID
                        OAuth2 client ID for authentication
  --client-secret CLIENT_SECRET
                        OAuth2 client secret for authentication
  --token-url TOKEN_URL
                        OAuth2 token URL for authentication
  --verify-ssl [VALUE]  Control SSL verification when acting as a client. Use without a value to force verification, pass 'false' to disable, or provide a path to a PEM bundle.
  --no-verify-ssl       Disable SSL verification (alias for --verify-ssl false).

stdio client options:
  args                  Any extra arguments to the command to spawn the default server. Ignored if only named servers are defined.
  -e, --env KEY VALUE   Environment variables used when spawning the default server. Can be used multiple times. For named servers, environment is inherited or passed via --pass-environment.
  --cwd CWD             The working directory to use when spawning the default server process. Named servers inherit the proxy's CWD.
  --pass-environment, --no-pass-environment
                        Pass through all environment variables when spawning all server processes.
  --log-level LEVEL     Set the log level. Default is INFO.
  --debug, --no-debug   Enable debug mode with detailed logging output. Equivalent to --log-level DEBUG. If both --debug and --log-level are provided, --debug takes precedence.
  --named-server NAME COMMAND_STRING
                        Define a named stdio server. NAME is for the URL path /servers/NAME/. COMMAND_STRING is a single string with the command and its arguments (e.g., 'uvx mcp-server-fetch --timeout 10'). These servers inherit the proxy's CWD and environment from --pass-environment.
  --named-server-config FILE_PATH
                        Path to a JSON configuration file for named stdio servers. If provided, this will be the exclusive source for named server definitions, and any --named-server CLI arguments will be ignored.

HTTP server options:
  --port PORT           Port to expose the local MCP HTTP server on. Default is a random port
  --host HOST           Host to expose the local MCP HTTP server on. Default is 127.0.0.1
  --stateless, --no-stateless
                        Enable stateless mode for streamable http transports. Default is False
  --sse-port SSE_PORT   (deprecated) Same as --port
  --sse-host SSE_HOST   (deprecated) Same as --host
  --allow-origin ALLOW_ORIGIN [ALLOW_ORIGIN ...]
                        Allowed origins for the local MCP HTTP server. Can be used multiple times. Default is no CORS allowed.
  --expose-header HEADER
                        Headers to expose via Access-Control-Expose-Headers. Defaults to 'Mcp-Session-Id'. Can be used multiple times.

Examples:
  go-mcp-proxy http://localhost:8080/sse
  go-mcp-proxy --no-verify-ssl https://server.local/sse
  go-mcp-proxy --transport streamablehttp http://localhost:8080/mcp
  go-mcp-proxy --headers Authorization 'Bearer YOUR_TOKEN' http://localhost:8080/sse
  go-mcp-proxy --port 8080 -- your-command --arg1 value1 --arg2 value2
  go-mcp-proxy --named-server fetch 'uvx mcp-server-fetch' --port 8080
  go-mcp-proxy your-command --port 8080 -e KEY VALUE -e ANOTHER_KEY ANOTHER_VALUE
  go-mcp-proxy your-command --port 8080 --allow-origin='*'
`

type helpStyles struct {
	usage       lipgloss.Style
	usageRest   lipgloss.Style
	section     lipgloss.Style
	command     lipgloss.Style
	description lipgloss.Style
	example     lipgloss.Style
	muted       lipgloss.Style
}

func colorizeHelp(text string) string {
	styles := newHelpStyles()
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = colorizeHelpLine(line, styles)
	}
	return strings.Join(lines, "\n")
}

func newHelpStyles() helpStyles {
	renderer := lipgloss.NewRenderer(io.Discard)
	renderer.SetColorProfile(termenv.ANSI256)
	return helpStyles{
		usage:       lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("213")).Bold(true),
		usageRest:   lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("252")),
		section:     lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("117")).Bold(true),
		command:     lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("230")).Bold(true),
		description: lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("250")),
		example:     lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("220")),
		muted:       lipgloss.NewStyle().Renderer(renderer).Foreground(lipgloss.Color("244")),
	}
}

func colorizeHelpLine(line string, styles helpStyles) string {
	trimmed := strings.TrimSpace(line)
	switch {
	case line == "":
		return line
	case strings.HasPrefix(line, "usage: "):
		return styles.usage.Render("usage:") + styles.usageRest.Render(line[len("usage:"):])
	case isHelpSection(trimmed):
		return styles.section.Render(line)
	case strings.HasPrefix(trimmed, "go-mcp-proxy "):
		return styles.example.Render(line)
	case strings.HasPrefix(line, "                    ["):
		return styles.muted.Render(line)
	case isIndentedDescriptionLine(line):
		indent, text := splitIndent(line)
		return indent + styles.description.Render(text)
	case isHelpItemLine(line):
		return colorizeHelpItemLine(line, styles)
	default:
		return styles.description.Render(line)
	}
}

func colorizeHelpItemLine(line string, styles helpStyles) string {
	indent, rest := splitIndent(line)
	command, padding, description, ok := splitHelpColumns(rest)
	if !ok {
		return indent + styles.command.Render(rest)
	}
	return indent + styles.command.Render(command) + padding + styles.description.Render(description)
}

func splitIndent(line string) (string, string) {
	idx := 0
	for idx < len(line) && line[idx] == ' ' {
		idx++
	}
	return line[:idx], line[idx:]
}

func splitHelpColumns(line string) (command, padding, description string, ok bool) {
	for i := 1; i < len(line)-1; i++ {
		if line[i] != ' ' || line[i-1] == ' ' || line[i+1] != ' ' {
			continue
		}
		end := i + 1
		for end < len(line) && line[end] == ' ' {
			end++
		}
		if end >= len(line) {
			return "", "", "", false
		}
		return line[:i], line[i:end], line[end:], true
	}
	return "", "", "", false
}

func isIndentedDescriptionLine(line string) bool {
	return strings.HasPrefix(line, "                        ") && strings.TrimSpace(line) != ""
}

func isHelpItemLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "args") || strings.HasPrefix(trimmed, "command_or_url")
}

func isHelpSection(line string) bool {
	switch line {
	case "positional arguments:", "options:", "Remote MCP client options:", "stdio client options:", "HTTP server options:", "Examples:":
		return true
	default:
		return false
	}
}

type Mode string

const (
	ModeHTTPClient  Mode = "http-client"
	ModeStdioServer Mode = "stdio-server"
)

type Transport string

const (
	TransportSSE            Transport = "sse"
	TransportStreamableHTTP Transport = "streamablehttp"
)

var ErrMissingTarget = errors.New("Either a command_or_url for a default server or at least one --named-server (or --named-server-config) must be provided for stdio mode.")

type Options struct {
	Mode              Mode
	CommandOrURL      string
	Args              []string
	Headers           map[string]string
	Transport         Transport
	ClientID          string
	ClientSecret      string
	TokenURL          string
	VerifySSL         proxyconfig.VerifySSL
	PassEnvironment   bool
	LogLevel          string
	Debug             bool
	Server            proxyconfig.ServerSettings
	DefaultServer     proxyconfig.StdioServer
	NamedServers      map[string]proxyconfig.StdioServer
	NamedServerConfig string
}

func ParseArgs(args []string) (Options, error) {
	envFile, err := envFilePath(args)
	if err != nil {
		return Options{}, err
	}
	fileEnv := map[string]string{}
	if envFile != "" {
		fileEnv, err = loadEnvFile(envFile)
		if err != nil {
			return Options{}, err
		}
	}

	normalizedArgs, err := normalizePairFlags(args)
	if err != nil {
		return Options{}, err
	}

	var rawHeaders []string
	var rawEnv []string
	var rawNamedServers []string
	var verifySSL string
	var noVerifySSL bool
	var exposeHeaders []string
	var allowOrigins []string
	var commandArgs []string
	opts := Options{
		Headers:      map[string]string{},
		Transport:    TransportSSE,
		VerifySSL:    proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDefault},
		LogLevel:     "INFO",
		NamedServers: map[string]proxyconfig.StdioServer{},
	}

	cmd := &cobra.Command{
		Use:           "go-mcp-proxy [command_or_url] [args...]",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args:          cobra.ArbitraryArgs,
		RunE: func(_ *cobra.Command, positional []string) error {
			commandArgs = append(commandArgs, positional...)
			return nil
		},
	}
	addFlags(cmd, &opts, &rawHeaders, &rawEnv, &rawNamedServers, &verifySSL, &noVerifySSL, &allowOrigins, &exposeHeaders, &opts.DefaultServer.CWD)

	v := viper.New()
	v.SetEnvPrefix("GO_MCP_PROXY")
	v.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))
	v.AutomaticEnv()
	if err := v.BindPFlags(cmd.Flags()); err != nil {
		return Options{}, err
	}

	cmd.SetArgs(normalizedArgs)
	if err := cmd.Execute(); err != nil {
		return Options{}, err
	}

	if err := applyEnvDefaults(cmd, v, fileEnv, &opts, &rawHeaders, &rawEnv, &rawNamedServers, &verifySSL, &noVerifySSL, &allowOrigins, &exposeHeaders, &opts.DefaultServer.CWD); err != nil {
		return Options{}, err
	}

	if noVerifySSL {
		opts.VerifySSL = proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}
	} else if verifySSL != "" {
		opts.VerifySSL = proxyconfig.NormalizeVerifySSL(verifySSL)
	} else if configIsSet(fileEnv, "ca-bundle-pem") {
		if caBundlePEM := configValue(fileEnv, v, "ca-bundle-pem"); strings.TrimSpace(caBundlePEM) != "" {
			opts.VerifySSL = proxyconfig.VerifySSL{
				Mode:        proxyconfig.VerifySSLCABundlePEM,
				CABundlePEM: caBundlePEM,
			}
		}
	}

	opts.Headers, err = pairsToMap(rawHeaders, "headers")
	if err != nil {
		return Options{}, err
	}
	for key, value := range headerEnv(fileEnv) {
		if !hasHeader(opts.Headers, key) {
			opts.Headers[key] = value
		}
	}
	defaultEnvOverrides, err := pairsToMap(rawEnv, "env")
	if err != nil {
		return Options{}, err
	}
	baseEnv := map[string]string{}
	if opts.PassEnvironment {
		baseEnv = mergeEnv(os.Environ(), nil)
	}
	defaultEnv := copyMap(baseEnv)
	for key, value := range defaultEnvOverrides {
		defaultEnv[key] = value
	}

	stateless := v.GetBool("stateless")
	host := v.GetString("host")
	if !cmd.Flags().Changed("host") && cmd.Flags().Changed("sse-host") {
		host = v.GetString("sse-host")
	}
	port := v.GetInt("port")
	if !cmd.Flags().Changed("port") && cmd.Flags().Changed("sse-port") {
		port = v.GetInt("sse-port")
	}
	opts.Server = proxyconfig.NewServerSettings(proxyconfig.ServerOptions{
		Host:          host,
		Port:          port,
		Stateless:     stateless,
		AllowOrigins:  allowOrigins,
		ExposeHeaders: exposeHeaders,
		LogLevel:      effectiveLogLevel(opts.LogLevel, opts.Debug),
	})

	if len(commandArgs) > 0 {
		opts.CommandOrURL = commandArgs[0]
		opts.Args = append([]string(nil), commandArgs[1:]...)
	}
	if opts.CommandOrURL == "" {
		if configIsSet(fileEnv, "url") {
			opts.CommandOrURL = configValue(fileEnv, v, "url")
		} else {
			opts.CommandOrURL = envValue(fileEnv, "SSE_URL")
		}
	}
	if token := envValue(fileEnv, "API_ACCESS_TOKEN"); token != "" && !hasHeader(opts.Headers, "Authorization") {
		opts.Headers["Authorization"] = "Bearer " + token
	}
	if opts.CommandOrURL == "" && opts.NamedServerConfig == "" && len(rawNamedServers) == 0 {
		return Options{}, ErrMissingTarget
	}

	if isHTTPURL(opts.CommandOrURL) {
		opts.Mode = ModeHTTPClient
		return opts, nil
	}

	opts.Mode = ModeStdioServer
	if opts.CommandOrURL != "" {
		opts.DefaultServer = proxyconfig.StdioServer{
			Command: opts.CommandOrURL,
			Args:    append([]string(nil), opts.Args...),
			Env:     defaultEnv,
			CWD:     opts.DefaultServer.CWD,
		}
	}
	if opts.NamedServerConfig == "" {
		opts.NamedServers, err = parseNamedServers(rawNamedServers, baseEnv)
		if err != nil {
			return Options{}, err
		}
	}
	if opts.DefaultServer.Command == "" && opts.NamedServerConfig == "" && len(opts.NamedServers) == 0 {
		return Options{}, ErrMissingTarget
	}
	return opts, nil
}

func applyEnvDefaults(cmd *cobra.Command, v *viper.Viper, fileEnv map[string]string, opts *Options, rawHeaders, rawEnv, rawNamedServers *[]string, verifySSL *string, noVerifySSL *bool, allowOrigins, exposeHeaders *[]string, cwd *string) error {
	if !cmd.Flags().Changed("headers") {
		*rawHeaders = configList(fileEnv, "headers")
	}
	if !cmd.Flags().Changed("env") {
		*rawEnv = configList(fileEnv, "env")
	}
	if !cmd.Flags().Changed("named-server") {
		*rawNamedServers = configList(fileEnv, "named-server")
	}
	if !cmd.Flags().Changed("allow-origin") {
		*allowOrigins = configList(fileEnv, "allow-origin")
	}
	if !cmd.Flags().Changed("expose-header") {
		*exposeHeaders = configList(fileEnv, "expose-header")
	}
	if !cmd.Flags().Changed("transport") && configIsSet(fileEnv, "transport") {
		var transport transportValue
		if err := transport.Set(configValue(fileEnv, v, "transport")); err != nil {
			return err
		}
		opts.Transport = Transport(transport)
	}
	setStringFromConfig(cmd, v, fileEnv, "client-id", &opts.ClientID)
	setStringFromConfig(cmd, v, fileEnv, "client-secret", &opts.ClientSecret)
	setStringFromConfig(cmd, v, fileEnv, "token-url", &opts.TokenURL)
	setStringFromConfig(cmd, v, fileEnv, "named-server-config", &opts.NamedServerConfig)
	setStringFromConfig(cmd, v, fileEnv, "cwd", cwd)

	if !cmd.Flags().Changed("verify-ssl") && configIsSet(fileEnv, "verify-ssl") {
		*verifySSL = configValue(fileEnv, v, "verify-ssl")
	}
	if !cmd.Flags().Changed("no-verify-ssl") {
		value, err := configBool(fileEnv, "no-verify-ssl")
		if err != nil {
			return err
		}
		if value {
			*noVerifySSL = true
		}
	}
	if !cmd.Flags().Changed("pass-environment") && configIsSet(fileEnv, "pass-environment") {
		value, err := configBool(fileEnv, "pass-environment")
		if err != nil {
			return err
		}
		opts.PassEnvironment = value
	}
	if !cmd.Flags().Changed("pass-environment") {
		value, err := configBool(fileEnv, "no-pass-environment")
		if err != nil {
			return err
		}
		if value {
			opts.PassEnvironment = false
		}
	}
	if !cmd.Flags().Changed("debug") && configIsSet(fileEnv, "debug") {
		value, err := configBool(fileEnv, "debug")
		if err != nil {
			return err
		}
		opts.Debug = value
	}
	if !cmd.Flags().Changed("debug") {
		value, err := configBool(fileEnv, "no-debug")
		if err != nil {
			return err
		}
		if value {
			opts.Debug = false
		}
	}
	if !cmd.Flags().Changed("stateless") && configIsSet(fileEnv, "stateless") {
		value, err := configBool(fileEnv, "stateless")
		if err != nil {
			return err
		}
		if err := setFlagValue(cmd, "stateless", "stateless", fmt.Sprintf("%t", value)); err != nil {
			return err
		}
	}
	if !cmd.Flags().Changed("stateless") {
		value, err := configBool(fileEnv, "no-stateless")
		if err != nil {
			return err
		}
		if value {
			if err := setFlagValue(cmd, "no-stateless", "stateless", "false"); err != nil {
				return err
			}
		}
	}
	if !cmd.Flags().Changed("host") && configIsSet(fileEnv, "host") {
		if err := setFlagValue(cmd, "host", "host", configValue(fileEnv, v, "host")); err != nil {
			return err
		}
	}
	if !cmd.Flags().Changed("port") && configIsSet(fileEnv, "port") {
		if err := setFlagValue(cmd, "port", "port", configValue(fileEnv, v, "port")); err != nil {
			return err
		}
	}
	if !cmd.Flags().Changed("sse-host") && configIsSet(fileEnv, "sse-host") {
		if err := setFlagValue(cmd, "sse-host", "sse-host", configValue(fileEnv, v, "sse-host")); err != nil {
			return err
		}
	}
	if !cmd.Flags().Changed("sse-port") && configIsSet(fileEnv, "sse-port") {
		if err := setFlagValue(cmd, "sse-port", "sse-port", configValue(fileEnv, v, "sse-port")); err != nil {
			return err
		}
	}
	if !cmd.Flags().Changed("log-level") && configIsSet(fileEnv, "log-level") {
		var level logLevelValue
		if err := level.Set(configValue(fileEnv, v, "log-level")); err != nil {
			return err
		}
		opts.LogLevel = string(level)
	}
	return nil
}

func setStringFromConfig(cmd *cobra.Command, v *viper.Viper, fileEnv map[string]string, name string, dst *string) {
	if !cmd.Flags().Changed(name) && configIsSet(fileEnv, name) {
		*dst = configValue(fileEnv, v, name)
	}
}

func setFlagValue(cmd *cobra.Command, envKeyName, flagName, value string) error {
	if err := cmd.Flags().Set(flagName, value); err != nil {
		return fmt.Errorf("invalid %s: %w", envName(envKeyName), err)
	}
	return nil
}

func configList(fileEnv map[string]string, name string) []string {
	value, ok := configLookup(fileEnv, name)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	fields := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '\n' })
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		field = strings.TrimSpace(field)
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

func configBool(fileEnv map[string]string, name string) (bool, error) {
	value, ok := configLookup(fileEnv, name)
	if !ok {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "t", "true", "y", "yes", "on":
		return true, nil
	case "0", "f", "false", "n", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean for %s: %q", envName(name), value)
	}
}

func configValue(fileEnv map[string]string, v *viper.Viper, name string) string {
	if envIsSet(name) {
		return v.GetString(name)
	}
	return fileEnv[envName(name)]
}

func configIsSet(fileEnv map[string]string, name string) bool {
	_, ok := configLookup(fileEnv, name)
	return ok
}

func configLookup(fileEnv map[string]string, name string) (string, bool) {
	if value, ok := os.LookupEnv(envName(name)); ok {
		return value, true
	}
	value, ok := fileEnv[envName(name)]
	return value, ok
}

func envValue(fileEnv map[string]string, name string) string {
	if value, ok := os.LookupEnv(name); ok {
		return value
	}
	return fileEnv[name]
}

func envIsSet(name string) bool {
	_, ok := os.LookupEnv(envName(name))
	return ok
}

func envName(name string) string {
	return "GO_MCP_PROXY_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
}

func headerEnv(fileEnv map[string]string) map[string]string {
	const prefix = "GO_MCP_PROXY_HEADER_"
	values := map[string]string{}
	for key, value := range fileEnv {
		if strings.HasPrefix(key, prefix) && value != "" {
			values[key] = value
		}
	}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		key = strings.ToUpper(key)
		if strings.HasPrefix(key, prefix) && value != "" {
			values[key] = value
		}
	}

	headers := make(map[string]string, len(values))
	for key, value := range values {
		headers[headerNameFromEnvSuffix(strings.TrimPrefix(key, prefix))] = value
	}
	return headers
}

func headerNameFromEnvSuffix(suffix string) string {
	parts := strings.Split(suffix, "_")
	for i, part := range parts {
		part = strings.ToLower(part)
		if part == "" {
			continue
		}
		if part == "cf" {
			parts[i] = "CF"
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, "-")
}

func addFlags(cmd *cobra.Command, opts *Options, rawHeaders, rawEnv, rawNamedServers *[]string, verifySSL *string, noVerifySSL *bool, allowOrigins, exposeHeaders *[]string, cwd *string) {
	if opts == nil {
		opts = &Options{Transport: TransportSSE, LogLevel: "INFO"}
	}
	if rawHeaders == nil {
		rawHeaders = new([]string)
	}
	if rawEnv == nil {
		rawEnv = new([]string)
	}
	if rawNamedServers == nil {
		rawNamedServers = new([]string)
	}
	if verifySSL == nil {
		verifySSL = new(string)
	}
	if noVerifySSL == nil {
		noVerifySSL = new(bool)
	}
	if allowOrigins == nil {
		allowOrigins = new([]string)
	}
	if exposeHeaders == nil {
		exposeHeaders = new([]string)
	}
	if cwd == nil {
		cwd = new(string)
	}

	cmd.Flags().StringArrayVarP(rawHeaders, "headers", "H", nil, "Headers to pass to the SSE server.")
	cmd.Flags().Bool("version", false, "Show the version and exit.")
	cmd.Flags().Var((*transportValue)(&opts.Transport), "transport", "Transport to use for the client.")
	cmd.Flags().StringVar(&opts.ClientID, "client-id", "", "OAuth2 client ID for authentication.")
	cmd.Flags().StringVar(&opts.ClientSecret, "client-secret", "", "OAuth2 client secret for authentication.")
	cmd.Flags().StringVar(&opts.TokenURL, "token-url", "", "OAuth2 token URL for authentication.")
	cmd.Flags().StringVar(verifySSL, "verify-ssl", "", "Control SSL verification.")
	cmd.Flags().BoolVar(noVerifySSL, "no-verify-ssl", false, "Disable SSL verification.")
	cmd.Flags().StringArrayVarP(rawEnv, "env", "e", nil, "Environment variables used when spawning the default server.")
	cmd.Flags().String("env-file", "", "Path to a dotenv file with proxy configuration defaults.")
	cmd.Flags().StringVar(cwd, "cwd", "", "Working directory for the default server process.")
	cmd.Flags().BoolVar(&opts.PassEnvironment, "pass-environment", false, "Pass through all environment variables.")
	cmd.Flags().Bool("no-pass-environment", false, "Do not pass through all environment variables.")
	cmd.Flags().Var((*logLevelValue)(&opts.LogLevel), "log-level", "Set the log level.")
	cmd.Flags().BoolVar(&opts.Debug, "debug", false, "Enable debug mode.")
	cmd.Flags().Bool("no-debug", false, "Disable debug mode.")
	cmd.Flags().StringArrayVar(rawNamedServers, "named-server", nil, "Define a named stdio server.")
	cmd.Flags().StringVar(&opts.NamedServerConfig, "named-server-config", "", "Path to a JSON configuration file for named stdio servers.")
	cmd.Flags().Int("port", 0, "Port to expose an SSE server on.")
	cmd.Flags().String("host", "127.0.0.1", "Host to expose an SSE server on.")
	cmd.Flags().Bool("stateless", false, "Enable stateless mode for streamable http transports.")
	cmd.Flags().Bool("no-stateless", false, "Disable stateless mode.")
	cmd.Flags().Int("sse-port", 0, "(deprecated) Same as --port.")
	cmd.Flags().String("sse-host", "127.0.0.1", "(deprecated) Same as --host.")
	cmd.Flags().StringArrayVar(allowOrigins, "allow-origin", nil, "Allowed origins for the SSE server.")
	cmd.Flags().StringArrayVar(exposeHeaders, "expose-header", nil, "Headers to expose via Access-Control-Expose-Headers.")
	cmd.Flags().Lookup("verify-ssl").NoOptDefVal = "true"
}

func envFilePath(args []string) (string, error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if value, ok := strings.CutPrefix(arg, "--env-file="); ok {
			if value == "" {
				return "", fmt.Errorf("--env-file requires a value")
			}
			return value, nil
		}
		if arg == "--env-file" {
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return "", fmt.Errorf("--env-file requires a value")
			}
			return args[i+1], nil
		}
	}
	return os.Getenv(envName("env-file")), nil
}

func loadEnvFile(path string) (map[string]string, error) {
	values, err := godotenv.Read(path)
	if err != nil {
		return nil, fmt.Errorf("read env-file %q: %w", path, err)
	}
	out := make(map[string]string, len(values))
	for key, value := range values {
		out[strings.ToUpper(key)] = value
	}
	return out, nil
}

func normalizePairFlags(args []string) ([]string, error) {
	pairFlags := map[string]bool{
		"-H":             true,
		"--headers":      true,
		"-e":             true,
		"--env":          true,
		"--named-server": true,
	}
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out = append(out, args[i:]...)
			break
		}
		if arg == "--verify-ssl" {
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				out = append(out, "--verify-ssl="+args[i+1])
				i++
				continue
			}
			out = append(out, "--verify-ssl=true")
			continue
		}
		switch arg {
		case "--no-pass-environment":
			out = append(out, "--pass-environment=false")
			continue
		case "--no-debug":
			out = append(out, "--debug=false")
			continue
		case "--no-stateless":
			out = append(out, "--stateless=false")
			continue
		case "--allow-origin":
			if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
				return nil, fmt.Errorf("%s requires at least one value", arg)
			}
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				out = append(out, arg, args[i+1])
				i++
			}
			continue
		}
		if !pairFlags[arg] {
			out = append(out, arg)
			continue
		}
		if i+2 >= len(args) {
			return nil, fmt.Errorf("%s requires two values", arg)
		}
		if isKnownFlag(args[i+1]) || isKnownFlag(args[i+2]) {
			return nil, fmt.Errorf("%s requires two values", arg)
		}
		out = append(out, arg, args[i+1]+"="+args[i+2])
		i += 2
	}
	return out, nil
}

func isKnownFlag(value string) bool {
	name, _, _ := strings.Cut(value, "=")
	switch name {
	case "-h", "--help",
		"-H", "--headers",
		"-e", "--env",
		"--named-server",
		"--version",
		"--transport",
		"--client-id",
		"--client-secret",
		"--token-url",
		"--verify-ssl",
		"--no-verify-ssl",
		"--cwd",
		"--env-file",
		"--pass-environment",
		"--no-pass-environment",
		"--log-level",
		"--debug",
		"--no-debug",
		"--named-server-config",
		"--port",
		"--host",
		"--stateless",
		"--no-stateless",
		"--sse-port",
		"--sse-host",
		"--allow-origin",
		"--expose-header":
		return true
	default:
		return false
	}
}

func pairsToMap(values []string, flagName string) (map[string]string, error) {
	out := make(map[string]string, len(values))
	for _, value := range values {
		key, val, ok := strings.Cut(value, "=")
		if !ok || key == "" || val == "" {
			return nil, fmt.Errorf("invalid %s pair %q", flagName, value)
		}
		out[key] = val
	}
	return out, nil
}

func hasHeader(headers map[string]string, want string) bool {
	for key := range headers {
		if strings.EqualFold(key, want) {
			return true
		}
	}
	return false
}

func parseNamedServers(values []string, baseEnv map[string]string) (map[string]proxyconfig.StdioServer, error) {
	servers := make(map[string]proxyconfig.StdioServer, len(values))
	for _, value := range values {
		name, commandString, ok := strings.Cut(value, "=")
		if !ok || name == "" || commandString == "" {
			return nil, fmt.Errorf("invalid named server definition %q", value)
		}
		if err := proxyconfig.ValidateServerName(name); err != nil {
			return nil, err
		}
		parts, err := splitCommand(commandString)
		if err != nil {
			return nil, err
		}
		if len(parts) == 0 {
			continue
		}
		servers[name] = proxyconfig.StdioServer{
			Command: parts[0],
			Args:    append([]string(nil), parts[1:]...),
			Env:     copyMap(baseEnv),
		}
	}
	return servers, nil
}

func splitCommand(command string) ([]string, error) {
	var parts []string
	var current strings.Builder
	var quote rune
	escaped := false
	for _, r := range command {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				current.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			if current.Len() > 0 {
				parts = append(parts, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if escaped {
		current.WriteRune('\\')
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in command %q", command)
	}
	if current.Len() > 0 {
		parts = append(parts, current.String())
	}
	return parts, nil
}

func isHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

func effectiveLogLevel(level string, debug bool) string {
	if debug {
		return "DEBUG"
	}
	return level
}

func mergeEnv(environ []string, overrides map[string]string) map[string]string {
	out := make(map[string]string, len(environ)+len(overrides))
	for _, entry := range environ {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			out[key] = value
		}
	}
	for key, value := range overrides {
		out[key] = value
	}
	return out
}

func copyMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

type transportValue Transport

func (v *transportValue) String() string {
	if v == nil || *v == "" {
		return string(TransportSSE)
	}
	return string(*v)
}

func (v *transportValue) Set(value string) error {
	switch Transport(value) {
	case TransportSSE, TransportStreamableHTTP:
		*v = transportValue(value)
		return nil
	default:
		return fmt.Errorf("unsupported transport %q", value)
	}
}

func (*transportValue) Type() string {
	return "transport"
}

type logLevelValue string

func (v *logLevelValue) String() string {
	if v == nil || *v == "" {
		return "INFO"
	}
	return string(*v)
}

func (v *logLevelValue) Set(value string) error {
	switch value {
	case "DEBUG", "INFO", "WARNING", "ERROR", "CRITICAL":
		*v = logLevelValue(value)
		return nil
	default:
		return fmt.Errorf("unsupported log level %q", value)
	}
}

func (*logLevelValue) Type() string {
	return "log-level"
}
