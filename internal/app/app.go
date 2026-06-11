package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/jeeftor/go-mcp-proxy/internal/cli"
	"github.com/jeeftor/go-mcp-proxy/internal/runtime"
)

var Version = "0.1.0"

func Run(ctx context.Context, args []string) error {
	return RunWithOutput(ctx, args, os.Stdout)
}

func RunWithOutput(ctx context.Context, args []string, stdout io.Writer) error {
	if wantsVersion(args) {
		_, err := fmt.Fprintf(stdout, "go-mcp-proxy %s\n", Version)
		return err
	}
	if wantsHelp(args) {
		return writeHelp(stdout)
	}
	opts, err := cli.ParseArgs(args)
	if err != nil {
		if errors.Is(err, cli.ErrMissingTarget) {
			if helpErr := writeHelp(stdout); helpErr != nil {
				return helpErr
			}
		}
		return err
	}
	configureLogging(os.Stderr, opts.Server.LogLevel)
	return runtime.Runner{}.Run(ctx, opts)
}

func writeHelp(stdout io.Writer) error {
	if shouldColorHelp(stdout) {
		return cli.WriteHelpColor(stdout)
	}
	return cli.WriteHelp(stdout)
}

func shouldColorHelp(stdout io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	file, ok := stdout.(*os.File)
	if !ok {
		return false
	}
	stat, err := file.Stat()
	if err != nil {
		return false
	}
	return stat.Mode()&os.ModeCharDevice != 0
}

func configureLogging(stderr io.Writer, level string) {
	var slogLevel slog.Level
	switch level {
	case "DEBUG":
		slogLevel = slog.LevelDebug
	case "WARNING":
		slogLevel = slog.LevelWarn
	case "ERROR":
		slogLevel = slog.LevelError
	case "CRITICAL":
		slogLevel = slog.LevelError + 4
	default:
		slogLevel = slog.LevelInfo
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slogLevel})))
}

func wantsHelp(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--help" || arg == "-h" {
			return true
		}
	}
	return false
}

func wantsVersion(args []string) bool {
	for _, arg := range args {
		if arg == "--" {
			return false
		}
		if arg == "--version" {
			return true
		}
	}
	return false
}
