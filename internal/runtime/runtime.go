package runtime

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/jeeftor/go-mcp-proxy/internal/cli"
	"github.com/jeeftor/go-mcp-proxy/internal/httpclient"
	"github.com/jeeftor/go-mcp-proxy/internal/mcpproxy"
	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
	httpserver "github.com/jeeftor/go-mcp-proxy/internal/server"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Runner struct {
	RunClientProxyFunc   func(context.Context, mcp.Transport) error
	BuildHTTPHandlerFunc func(context.Context, cli.Options) (http.Handler, error)
	ServeHTTPFunc        func(context.Context, string, int, http.Handler) error
}

var reportListeningAddress = func(addr string) {
	slog.Info("serving MCP proxy", "addr", addr)
}

var shutdownTimeout = 5 * time.Second

func (r Runner) Run(ctx context.Context, opts cli.Options) error {
	switch opts.Mode {
	case cli.ModeHTTPClient:
		transport, err := r.clientTransport(opts)
		if err != nil {
			return err
		}
		run := r.RunClientProxyFunc
		if run == nil {
			run = RunClientProxy
		}
		return run(ctx, transport)
	case cli.ModeStdioServer:
		build := r.BuildHTTPHandlerFunc
		if build == nil {
			build = BuildHTTPHandler
		}
		handler, err := build(ctx, opts)
		if err != nil {
			return err
		}
		serve := r.ServeHTTPFunc
		if serve == nil {
			serve = ServeHTTP
		}
		return serve(ctx, opts.Server.BindHost, opts.Server.Port, handler)
	default:
		return fmt.Errorf("unsupported mode %q", opts.Mode)
	}
}

func (r Runner) clientTransport(opts cli.Options) (mcp.Transport, error) {
	client, err := httpclient.NewClient(httpclient.Config{
		Headers:     opts.Headers,
		AccessToken: "",
		OAuth: httpclient.OAuthConfig{
			ClientID:     opts.ClientID,
			ClientSecret: opts.ClientSecret,
			TokenURL:     opts.TokenURL,
		},
		VerifySSL: opts.VerifySSL,
	})
	if err != nil {
		return nil, err
	}
	switch opts.Transport {
	case cli.TransportSSE:
		return &mcp.SSEClientTransport{Endpoint: opts.CommandOrURL, HTTPClient: client}, nil
	case cli.TransportStreamableHTTP:
		return &mcp.StreamableClientTransport{Endpoint: opts.CommandOrURL, HTTPClient: client}, nil
	default:
		return nil, fmt.Errorf("unsupported transport %q", opts.Transport)
	}
}

func RunClientProxy(ctx context.Context, transport mcp.Transport) error {
	progressRouter := mcpproxy.NewProgressRouter()
	upstreamClient := mcp.NewClient(&mcp.Implementation{Name: "go-mcp-proxy-client"}, progressRouter.ClientOptions())
	upstream, err := upstreamClient.Connect(ctx, transport, nil)
	if err != nil {
		return err
	}
	defer upstream.Close()

	proxy, err := mcpproxy.New(ctx, upstream, mcpproxy.Options{
		Name:           "go-mcp-proxy",
		ProgressRouter: progressRouter,
	})
	if err != nil {
		return err
	}
	return proxy.Run(ctx, &mcp.StdioTransport{})
}

func BuildHTTPHandler(ctx context.Context, opts cli.Options) (http.Handler, error) {
	servers := make(map[string]*mcp.Server)
	if opts.DefaultServer.Command != "" {
		srv, err := proxyForCommand(ctx, "default", opts.DefaultServer)
		if err != nil {
			return nil, err
		}
		servers["default"] = srv
	}

	named := opts.NamedServers
	if opts.NamedServerConfig != "" {
		loaded, err := proxyconfig.LoadNamedServerConfig(opts.NamedServerConfig, baseEnv(opts.PassEnvironment))
		if err != nil {
			return nil, err
		}
		named = loaded
	}
	for name, serverConfig := range named {
		srv, err := proxyForCommand(ctx, name, serverConfig)
		if err != nil {
			return nil, err
		}
		servers[name] = srv
	}
	if len(servers) == 0 {
		return nil, fmt.Errorf("no servers configured")
	}
	return httpserver.NewMux(servers, opts.Server), nil
}

func proxyForCommand(ctx context.Context, name string, serverConfig proxyconfig.StdioServer) (*mcp.Server, error) {
	cmd := exec.CommandContext(ctx, serverConfig.Command, serverConfig.Args...)
	if serverConfig.CWD != "" {
		cmd.Dir = serverConfig.CWD
	}
	if serverConfig.Env != nil {
		cmd.Env = envSlice(serverConfig.Env)
	}
	progressRouter := mcpproxy.NewProgressRouter()
	client := mcp.NewClient(&mcp.Implementation{Name: "go-mcp-proxy-" + name}, progressRouter.ClientOptions())
	upstream, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, err
	}
	return mcpproxy.New(ctx, upstream, mcpproxy.Options{
		Name:           "go-mcp-proxy-" + name,
		ProgressRouter: progressRouter,
	})
}

func ServeHTTP(ctx context.Context, host string, port int, handler http.Handler) error {
	addr := fmt.Sprintf("%s:%d", host, port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	reportListeningAddress(listener.Addr().String())
	server := &http.Server{Handler: handler}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			_ = server.Close()
		}
	}()
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func baseEnv(pass bool) map[string]string {
	if !pass {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			out[key] = value
		}
	}
	return out
}

func envSlice(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for key, value := range env {
		out = append(out, key+"="+value)
	}
	return out
}
