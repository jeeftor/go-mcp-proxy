package proxyconfig

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestNormalizeVerifySSL(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want VerifySSL
	}{
		{
			name: "false disables verification",
			in:   "false",
			want: VerifySSL{Mode: VerifySSLDisabled},
		},
		{
			name: "true forces verification",
			in:   "true",
			want: VerifySSL{Mode: VerifySSLEnabled},
		},
		{
			name: "cert path is preserved",
			in:   "certs.pem",
			want: VerifySSL{Mode: VerifySSLCABundle, CABundlePath: "certs.pem"},
		},
		{
			name: "numeric zero disables verification",
			in:   "0",
			want: VerifySSL{Mode: VerifySSLDisabled},
		},
		{
			name: "on enables verification",
			in:   "on",
			want: VerifySSL{Mode: VerifySSLEnabled},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := NormalizeVerifySSL(tt.in)
			if got != tt.want {
				t.Fatalf("NormalizeVerifySSL(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestServerSettingsDefaultExposeHeaders(t *testing.T) {
	settings := NewServerSettings(ServerOptions{
		Host: "127.0.0.1",
		Port: 8080,
	})

	want := []string{"mcp-session-id"}
	if !reflect.DeepEqual(settings.ExposeHeaders, want) {
		t.Fatalf("ExposeHeaders = %#v, want %#v", settings.ExposeHeaders, want)
	}
}

func TestServerSettingsCustomExposeHeaders(t *testing.T) {
	settings := NewServerSettings(ServerOptions{
		Host:          "127.0.0.1",
		Port:          8080,
		ExposeHeaders: []string{"Header-One", "Header-Two"},
	})

	want := []string{"Header-One", "Header-Two"}
	if !reflect.DeepEqual(settings.ExposeHeaders, want) {
		t.Fatalf("ExposeHeaders = %#v, want %#v", settings.ExposeHeaders, want)
	}
}

func TestLoadNamedServerConfig(t *testing.T) {
	configPath := writeJSONConfig(t, map[string]any{
		"mcpServers": map[string]any{
			"server1": map[string]any{
				"command": "echo",
				"args":    []string{"hello"},
				"env": map[string]string{
					"FOO": "bar",
				},
				"enabled": true,
			},
			"server2": map[string]any{
				"command": "cat",
				"args":    []string{"file.txt"},
			},
			"disabled": map[string]any{
				"command": "false",
				"enabled": false,
			},
			"disabled_field": map[string]any{
				"command":  "false",
				"disabled": true,
			},
		},
	})

	got, err := LoadNamedServerConfig(configPath, map[string]string{"PASSED": "env_value"})
	if err != nil {
		t.Fatalf("LoadNamedServerConfig returned error: %v", err)
	}

	want := map[string]StdioServer{
		"server1": {
			Command: "echo",
			Args:    []string{"hello"},
			Env:     map[string]string{"PASSED": "env_value", "FOO": "bar"},
		},
		"server2": {
			Command: "cat",
			Args:    []string{"file.txt"},
			Env:     map[string]string{"PASSED": "env_value"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadNamedServerConfig = %#v, want %#v", got, want)
	}
}

func TestLoadNamedServerConfigRejectsInvalidServerName(t *testing.T) {
	configPath := writeJSONConfig(t, map[string]any{
		"mcpServers": map[string]any{
			"bad/name": map[string]any{
				"command": "echo",
			},
		},
	})

	_, err := LoadNamedServerConfig(configPath, nil)
	if err == nil {
		t.Fatal("LoadNamedServerConfig returned nil error, want invalid server name error")
	}
}

func TestLoadNamedServerConfigRejectsMissingMCPServers(t *testing.T) {
	configPath := writeJSONConfig(t, map[string]any{"some_other_key": "value"})

	_, err := LoadNamedServerConfig(configPath, nil)
	if !errors.Is(err, ErrMissingMCPServers) {
		t.Fatalf("LoadNamedServerConfig error = %v, want ErrMissingMCPServers", err)
	}
}

func TestLoadNamedServerConfigRejectsInvalidEntries(t *testing.T) {
	configPath := writeJSONConfig(t, map[string]any{
		"mcpServers": map[string]any{
			"not_a_dict": "invalid",
			"no_command": map[string]any{
				"args": []string{"arg1"},
			},
			"bad_args": map[string]any{
				"command": "echo",
				"args":    "not-a-list",
			},
			"valid": map[string]any{
				"command": "true",
			},
		},
	})

	_, err := LoadNamedServerConfig(configPath, nil)
	if err == nil {
		t.Fatal("LoadNamedServerConfig returned nil error, want invalid entry error")
	}
}

func writeJSONConfig(t *testing.T, data map[string]any) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "servers.json")
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatalf("os.WriteFile failed: %v", err)
	}
	return path
}
