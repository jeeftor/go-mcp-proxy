package proxyconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

const DefaultExposeHeader = "mcp-session-id"

var ErrMissingMCPServers = errors.New("missing mcpServers key")

type VerifySSLMode string

const (
	VerifySSLDefault     VerifySSLMode = "default"
	VerifySSLEnabled     VerifySSLMode = "enabled"
	VerifySSLDisabled    VerifySSLMode = "disabled"
	VerifySSLCABundle    VerifySSLMode = "ca-bundle"
	VerifySSLCABundlePEM VerifySSLMode = "ca-bundle-pem"
)

type VerifySSL struct {
	Mode         VerifySSLMode
	CABundlePath string
	CABundlePEM  string
}

type ServerOptions struct {
	Host          string
	Port          int
	Stateless     bool
	AllowOrigins  []string
	ExposeHeaders []string
	LogLevel      string
}

type ServerSettings struct {
	BindHost      string
	Port          int
	Stateless     bool
	AllowOrigins  []string
	ExposeHeaders []string
	LogLevel      string
}

type StdioServer struct {
	Command string
	Args    []string
	Env     map[string]string
	CWD     string
}

func NormalizeVerifySSL(value string) VerifySSL {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return VerifySSL{Mode: VerifySSLEnabled}
	case "0", "false", "no", "off":
		return VerifySSL{Mode: VerifySSLDisabled}
	default:
		return VerifySSL{Mode: VerifySSLCABundle, CABundlePath: value}
	}
}

func NewServerSettings(opts ServerOptions) ServerSettings {
	exposeHeaders := append([]string(nil), opts.ExposeHeaders...)
	if len(exposeHeaders) == 0 {
		exposeHeaders = []string{DefaultExposeHeader}
	}

	return ServerSettings{
		BindHost:      opts.Host,
		Port:          opts.Port,
		Stateless:     opts.Stateless,
		AllowOrigins:  append([]string(nil), opts.AllowOrigins...),
		ExposeHeaders: exposeHeaders,
		LogLevel:      opts.LogLevel,
	}
}

// ValidateServerName returns an error when name is not safe to mount under /servers/<name>/.
func ValidateServerName(name string) error {
	if name == "" {
		return fmt.Errorf("server name is required")
	}
	if name == "default" {
		return fmt.Errorf("server name %q is reserved", name)
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '-' || r == '_':
		default:
			return fmt.Errorf("server name %q must contain only letters, digits, hyphens, and underscores", name)
		}
	}
	return nil
}

func LoadNamedServerConfig(path string, baseEnv map[string]string) (map[string]StdioServer, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var config struct {
		MCPServers *map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	if config.MCPServers == nil {
		return nil, fmt.Errorf("%w in %s", ErrMissingMCPServers, path)
	}

	servers := make(map[string]StdioServer)
	for name, rawServer := range *config.MCPServers {
		if err := ValidateServerName(name); err != nil {
			return nil, fmt.Errorf("invalid named server %q in %s: %w", name, path, err)
		}
		var serverConfig struct {
			Command  string            `json:"command"`
			Args     []string          `json:"args"`
			Env      map[string]string `json:"env"`
			Enabled  *bool             `json:"enabled"`
			Disabled bool              `json:"disabled"`
		}
		if err := json.Unmarshal(rawServer, &serverConfig); err != nil {
			return nil, fmt.Errorf("invalid named server %q in %s: %w", name, path, err)
		}
		if serverConfig.Disabled || (serverConfig.Enabled != nil && !*serverConfig.Enabled) {
			continue
		}
		if serverConfig.Command == "" {
			return nil, fmt.Errorf("invalid named server %q in %s: missing command", name, path)
		}
		if !jsonFieldIsStringArray(rawServer, "args") {
			return nil, fmt.Errorf("invalid named server %q in %s: args must be an array of strings", name, path)
		}

		env := copyStringMap(baseEnv)
		for key, value := range serverConfig.Env {
			env[key] = value
		}
		args := make([]string, 0, len(serverConfig.Args))
		args = append(args, serverConfig.Args...)

		servers[name] = StdioServer{
			Command: serverConfig.Command,
			Args:    args,
			Env:     env,
		}
	}

	return servers, nil
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func jsonFieldIsStringArray(raw json.RawMessage, field string) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return false
	}
	value, ok := fields[field]
	if !ok {
		return true
	}
	var values []string
	return json.Unmarshal(value, &values) == nil
}
