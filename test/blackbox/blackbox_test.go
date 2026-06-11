package blackbox_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var binaryPath string

func TestMain(m *testing.M) {
	repoRoot, err := findRepoRoot()
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}

	tmpDir, err := os.MkdirTemp("", "go-mcp-proxy-blackbox-*")
	if err != nil {
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	binaryPath = filepath.Join(tmpDir, "go-mcp-proxy")
	build := exec.Command("go", "build", "-o", binaryPath, ".")
	build.Dir = repoRoot
	build.Env = append(os.Environ(),
		"GOSUMDB=off",
		"GOCACHE="+filepath.Join(repoRoot, ".cache", "go-build"),
		"GOMODCACHE="+filepath.Join(repoRoot, ".cache", "gomod"),
	)
	if output, err := build.CombinedOutput(); err != nil {
		_, _ = os.Stderr.Write(output)
		_, _ = os.Stderr.WriteString(err.Error() + "\n")
		os.Exit(1)
	}

	os.Exit(m.Run())
}

func TestHelpPrintsPlainHelpWithoutTTY(t *testing.T) {
	result := runProxy(t, "--help")
	if result.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", result.exitCode, result.stderr)
	}
	if !strings.Contains(result.stdout, "usage:\n") || !strings.Contains(result.stdout, "go-mcp-proxy [options] <remote-url>") {
		t.Fatalf("stdout missing usage:\n%s", result.stdout)
	}
	for _, want := range []string{
		"--env-file FILE",
		"--transport {sse,streamablehttp}",
		"--named-server NAME COMMAND_STRING",
		"--expose-header HEADER",
	} {
		if !strings.Contains(result.stdout, want) {
			t.Fatalf("stdout missing %q:\n%s", want, result.stdout)
		}
	}
	if ansiPattern.MatchString(result.stdout) {
		t.Fatalf("non-TTY help contains ANSI styling:\n%q", result.stdout)
	}
	if result.stderr != "" {
		t.Fatalf("stderr = %q, want empty", result.stderr)
	}
}

func TestVersionPrintsVersion(t *testing.T) {
	result := runProxy(t, "--version")
	if result.exitCode != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", result.exitCode, result.stderr)
	}
	if strings.TrimSpace(result.stdout) != "go-mcp-proxy 0.1.0" {
		t.Fatalf("stdout = %q", result.stdout)
	}
	if result.stderr != "" {
		t.Fatalf("stderr = %q, want empty", result.stderr)
	}
}

func TestMissingTargetPrintsHelpAndError(t *testing.T) {
	result := runProxy(t)
	if result.exitCode != 1 {
		t.Fatalf("exit code = %d, want 1", result.exitCode)
	}
	if !strings.Contains(result.stdout, "usage:\n") || !strings.Contains(result.stdout, "go-mcp-proxy [options] <remote-url>") {
		t.Fatalf("stdout missing help:\n%s", result.stdout)
	}
	if !strings.Contains(result.stderr, "Either a command_or_url") {
		t.Fatalf("stderr missing missing-target error:\n%s", result.stderr)
	}
}

func TestEnvFileCanConfigureRemoteClientMode(t *testing.T) {
	envFile := writeEnvFile(t, `
GO_MCP_PROXY_TRANSPORT=streamablehttp
GO_MCP_PROXY_VERIFY_SSL=false
GO_MCP_PROXY_HEADERS="CF-Access-Client-Id=file-id,CF-Access-Client-Secret=file-secret"
SSE_URL=https://example.com/mcp
`)

	result := runProxy(t, "--env-file", envFile)
	if result.exitCode == 0 {
		t.Fatalf("expected connection failure because endpoint is fake, got success")
	}
	if strings.Contains(result.stdout, "usage: go-mcp-proxy") {
		t.Fatalf("stdout printed usage even though env-file provided target:\n%s", result.stdout)
	}
	if strings.Contains(result.stderr, "Either a command_or_url") {
		t.Fatalf("stderr reported missing target even though env-file provided SSE_URL:\n%s", result.stderr)
	}
}

func TestEnvFileRejectsInvalidBoolean(t *testing.T) {
	envFile := writeEnvFile(t, `
GO_MCP_PROXY_STATELESS=treu
`)

	result := runProxy(t, "--env-file", envFile, "uvx", "mcp-server-fetch")
	if result.exitCode != 1 {
		t.Fatalf("exit code = %d, want 1", result.exitCode)
	}
	if !strings.Contains(result.stderr, "invalid boolean for GO_MCP_PROXY_STATELESS") {
		t.Fatalf("stderr = %q", result.stderr)
	}
}

func TestCLIArgsOverrideEnvFileTarget(t *testing.T) {
	envFile := writeEnvFile(t, `
SSE_URL=https://env-file.example/sse
`)

	result := runProxy(t, "--env-file", envFile, "https://cli.example/sse")
	if result.exitCode == 0 {
		t.Fatalf("expected connection failure because endpoint is fake, got success")
	}
	if strings.Contains(result.stdout, "usage: go-mcp-proxy") {
		t.Fatalf("stdout printed usage:\n%s", result.stdout)
	}
	if strings.Contains(result.stderr, "Either a command_or_url") {
		t.Fatalf("stderr reported missing target:\n%s", result.stderr)
	}
}

func TestCommandHelpAfterDelimiterIsNotIntercepted(t *testing.T) {
	result := runProxy(t, "--", "definitely-missing-command", "--help")
	if result.exitCode == 0 {
		t.Fatal("expected command startup failure, got success")
	}
	if strings.Contains(result.stdout, "usage: go-mcp-proxy") {
		t.Fatalf("stdout printed proxy help for command arg --help:\n%s", result.stdout)
	}
	if strings.Contains(result.stderr, "Either a command_or_url") {
		t.Fatalf("stderr reported missing target instead of command startup failure:\n%s", result.stderr)
	}
}

type commandResult struct {
	exitCode int
	stdout   string
	stderr   string
}

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func runProxy(t *testing.T, args ...string) commandResult {
	t.Helper()
	cmd := exec.Command(binaryPath, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("command failed to start: %v", err)
		}
		exitCode = exitErr.ExitCode()
	}
	return commandResult{exitCode: exitCode, stdout: stdout.String(), stderr: stderr.String()}
}

func writeEnvFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proxy.env")
	if err := os.WriteFile(path, []byte(strings.TrimSpace(content)+"\n"), 0o600); err != nil {
		t.Fatalf("write env file: %v", err)
	}
	return path
}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", os.ErrNotExist
		}
		dir = parent
	}
}
