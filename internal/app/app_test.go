package app

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
)

func TestRunWithOutputVersion(t *testing.T) {
	var stdout bytes.Buffer
	if err := RunWithOutput(context.Background(), []string{"--version"}, &stdout); err != nil {
		t.Fatalf("RunWithOutput returned error: %v", err)
	}
	if stdout.String() != "go-mcp-proxy "+Version+"\n" {
		t.Fatalf("stdout = %q", stdout.String())
	}
}

func TestRunWithOutputHelp(t *testing.T) {
	var stdout bytes.Buffer
	if err := RunWithOutput(context.Background(), []string{"--help"}, &stdout); err != nil {
		t.Fatalf("RunWithOutput returned error: %v", err)
	}
	if got := stdout.String(); !bytes.Contains([]byte(got), []byte("usage:\n")) || !bytes.Contains([]byte(got), []byte("go-mcp-proxy [options] <remote-url>")) || !bytes.Contains([]byte(got), []byte("--transport")) {
		t.Fatalf("stdout = %q, want usage with transport flag", got)
	}
}

func TestRunWithOutputNoArgsPrintsHelpBeforeMissingTargetError(t *testing.T) {
	var stdout bytes.Buffer
	err := RunWithOutput(context.Background(), nil, &stdout)
	if err == nil {
		t.Fatal("RunWithOutput returned nil error, want missing target error")
	}
	if got := stdout.String(); !bytes.Contains([]byte(got), []byte("usage:\n")) || !bytes.Contains([]byte(got), []byte("go-mcp-proxy [options] <remote-url>")) || !bytes.Contains([]byte(got), []byte("Examples:")) {
		t.Fatalf("stdout = %q, want help text", got)
	}
	if err.Error() != "Either a command_or_url for a default server or at least one --named-server (or --named-server-config) must be provided for stdio mode." {
		t.Fatalf("error = %q", err.Error())
	}
}

func TestWantsVersionIgnoresCommandArgsAfterDelimiter(t *testing.T) {
	if wantsVersion([]string{"--", "uvx", "mcp-server-fetch", "--version"}) {
		t.Fatal("wantsVersion returned true for command args after --")
	}
}

func TestWantsHelpIgnoresCommandArgsAfterDelimiter(t *testing.T) {
	if wantsHelp([]string{"--", "uvx", "mcp-server-fetch", "--help"}) {
		t.Fatal("wantsHelp returned true for command args after --")
	}
}

func TestConfigureLoggingHonorsLogLevel(t *testing.T) {
	oldDefault := slog.Default()
	t.Cleanup(func() { slog.SetDefault(oldDefault) })

	var stderr bytes.Buffer
	configureLogging(&stderr, "INFO")
	slog.Debug("hidden")
	slog.Info("shown")
	if bytes.Contains(stderr.Bytes(), []byte("hidden")) {
		t.Fatalf("debug log was emitted at INFO level: %s", stderr.String())
	}
	if !bytes.Contains(stderr.Bytes(), []byte("shown")) {
		t.Fatalf("info log was not emitted at INFO level: %s", stderr.String())
	}

	stderr.Reset()
	configureLogging(&stderr, "DEBUG")
	slog.Debug("visible")
	if !bytes.Contains(stderr.Bytes(), []byte("visible")) {
		t.Fatalf("debug log was not emitted at DEBUG level: %s", stderr.String())
	}
}
