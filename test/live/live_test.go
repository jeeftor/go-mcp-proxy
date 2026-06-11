package live_test

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/joho/godotenv"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestLiveRemoteProxyListsTools(t *testing.T) {
	envFile := os.Getenv("GO_MCP_PROXY_LIVE_ENV_FILE")
	if envFile == "" {
		t.Skip("set GO_MCP_PROXY_LIVE_ENV_FILE to run the live remote proxy smoke test")
	}

	repoRoot := findRepoRoot(t)
	envFile = resolvePath(repoRoot, envFile)
	if _, err := os.Stat(envFile); err != nil {
		t.Fatalf("GO_MCP_PROXY_LIVE_ENV_FILE %q is not readable: %v", envFile, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "go", "run", ".", "--env-file", envFile)
	cmd.Dir = repoRoot
	cmd.Env = os.Environ()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	client := mcp.NewClient(&mcp.Implementation{Name: "go-mcp-proxy-live-test", Version: "v0.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("Connect returned error: %v\nstderr:\n%s", err, redactEnvValues(t, envFile, stderr.String()))
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools returned error: %v\nstderr:\n%s", err, redactEnvValues(t, envFile, stderr.String()))
	}
	if len(tools.Tools) == 0 {
		t.Fatalf("ListTools returned no tools\nstderr:\n%s", redactEnvValues(t, envFile, stderr.String()))
	}

	t.Logf("live proxy listed %d tools", len(tools.Tools))
}

func findRepoRoot(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("os.Getwd failed: %v", err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find repository root containing go.mod")
		}
		dir = parent
	}
}

func resolvePath(root, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(root, path)
}

func redactEnvValues(t *testing.T, envFile, output string) string {
	t.Helper()

	values, err := godotenv.Read(envFile)
	if err != nil {
		return output
	}
	redacted := output
	for _, value := range values {
		if value == "" {
			continue
		}
		redacted = strings.ReplaceAll(redacted, value, "<redacted>")
	}
	return redacted
}
