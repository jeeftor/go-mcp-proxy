package cli

import (
	"bytes"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
)

const upstreamMCPProxyVersion = "0.12.0"

func TestUpstreamMCPProxyHelpFlagParity(t *testing.T) {
	args := upstreamParityCommand(t)
	if len(args) == 0 {
		t.Skip("set GO_MCP_PROXY_UPSTREAM_PARITY=1 or GO_MCP_PROXY_UPSTREAM_BIN to run upstream mcp-proxy parity")
	}

	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("upstream help command failed: %v\nstderr:\n%s", err, stderr.String())
	}

	upstreamLong, _ := documentedHelpFlags(normalizeUpstreamHelp(stdout.String()))
	localLong, _ := documentedHelpFlags(helpText)
	delete(localLong, "--env-file")

	if diff := missingFlags(upstreamLong, localLong); len(diff) > 0 {
		t.Fatalf("local help is missing upstream flags: %s", strings.Join(diff, ", "))
	}
	if diff := missingFlags(localLong, upstreamLong); len(diff) > 0 {
		t.Fatalf("local help has unexpected upstream-parity flags: %s", strings.Join(diff, ", "))
	}
}

func upstreamParityCommand(t *testing.T) []string {
	t.Helper()
	if upstreamBin := os.Getenv("GO_MCP_PROXY_UPSTREAM_BIN"); upstreamBin != "" {
		return []string{upstreamBin, "--help"}
	}
	if os.Getenv("GO_MCP_PROXY_UPSTREAM_PARITY") != "1" {
		return nil
	}
	uvx, err := exec.LookPath("uvx")
	if err != nil {
		t.Skip("GO_MCP_PROXY_UPSTREAM_PARITY=1 requires uvx or GO_MCP_PROXY_UPSTREAM_BIN")
	}
	return []string{uvx, "--from", "mcp-proxy==" + upstreamMCPProxyVersion, "mcp-proxy", "--help"}
}

func normalizeUpstreamHelp(help string) string {
	return strings.ReplaceAll(help, "mcp-proxy", "go-mcp-proxy")
}

func missingFlags(want, got map[string]bool) []string {
	var missing []string
	for flag := range want {
		if !got[flag] {
			missing = append(missing, flag)
		}
	}
	sort.Strings(missing)
	return missing
}
