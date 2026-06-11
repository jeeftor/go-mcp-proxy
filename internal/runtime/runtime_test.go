package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/go-mcp-proxy/internal/cli"
	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const childStdioServerEnv = "GO_MCP_PROXY_RUNTIME_TEST_CHILD_STDIO"

func TestMain(m *testing.M) {
	if os.Getenv(childStdioServerEnv) == "1" {
		os.Unsetenv(childStdioServerEnv)
		runChildStdioServer()
		return
	}
	os.Exit(m.Run())
}

func TestHTTPClientModeSelectsSSETransport(t *testing.T) {
	var gotEndpoint string
	runner := Runner{
		RunClientProxyFunc: func(_ context.Context, transport mcp.Transport) error {
			sse, ok := transport.(*mcp.SSEClientTransport)
			if !ok {
				t.Fatalf("transport type = %T, want *mcp.SSEClientTransport", transport)
			}
			gotEndpoint = sse.Endpoint
			if sse.HTTPClient == nil {
				t.Fatal("SSE transport HTTPClient is nil")
			}
			return nil
		},
	}

	err := runner.Run(context.Background(), cli.Options{
		Mode:         cli.ModeHTTPClient,
		CommandOrURL: "https://example.com/sse",
		Transport:    cli.TransportSSE,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if gotEndpoint != "https://example.com/sse" {
		t.Fatalf("endpoint = %q", gotEndpoint)
	}
}

func TestHTTPClientModeSelectsStreamableTransport(t *testing.T) {
	runner := Runner{
		RunClientProxyFunc: func(_ context.Context, transport mcp.Transport) error {
			streamable, ok := transport.(*mcp.StreamableClientTransport)
			if !ok {
				t.Fatalf("transport type = %T, want *mcp.StreamableClientTransport", transport)
			}
			if streamable.Endpoint != "https://example.com/mcp" {
				t.Fatalf("endpoint = %q", streamable.Endpoint)
			}
			if streamable.HTTPClient == nil {
				t.Fatal("Streamable transport HTTPClient is nil")
			}
			return nil
		},
	}

	err := runner.Run(context.Background(), cli.Options{
		Mode:         cli.ModeHTTPClient,
		CommandOrURL: "https://example.com/mcp",
		Transport:    cli.TransportStreamableHTTP,
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
}

func TestHTTPClientTransportConnectsToRealHTTPServers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		transport cli.Transport
		handler   func(*mcp.Server) http.Handler
		path      string
	}{
		{
			name:      "sse",
			transport: cli.TransportSSE,
			handler: func(server *mcp.Server) http.Handler {
				return mcp.NewSSEHandler(func(*http.Request) *mcp.Server { return server }, nil)
			},
		},
		{
			name:      "streamable",
			transport: cli.TransportStreamableHTTP,
			handler: func(server *mcp.Server) http.Handler {
				return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
					JSONResponse: true,
				})
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newRuntimeHTTPTestServer(t)
			httpServer := httptest.NewServer(requireHeader("X-Test", "value", tc.handler(upstream)))
			defer httpServer.Close()

			transport, err := Runner{}.clientTransport(cli.Options{
				CommandOrURL: httpServer.URL + tc.path,
				Transport:    tc.transport,
				Headers:      map[string]string{"X-Test": "value"},
			})
			if err != nil {
				t.Fatalf("clientTransport returned error: %v", err)
			}
			assertHTTPUpstreamEcho(t, transport)
		})
	}
}

func TestStdioServerModeBuildsHTTPHandler(t *testing.T) {
	var called bool
	runner := Runner{
		BuildHTTPHandlerFunc: func(_ context.Context, opts cli.Options) (http.Handler, error) {
			called = true
			if opts.Mode != cli.ModeStdioServer {
				t.Fatalf("Mode = %s", opts.Mode)
			}
			return http.NewServeMux(), nil
		},
		ServeHTTPFunc: func(_ context.Context, _ string, _ int, _ http.Handler) error {
			return nil
		},
	}

	err := runner.Run(context.Background(), cli.Options{Mode: cli.ModeStdioServer})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if !called {
		t.Fatal("BuildHTTPHandlerFunc was not called")
	}
}

func TestBuildHTTPHandlerRejectsEmptyServerConfiguration(t *testing.T) {
	_, err := BuildHTTPHandler(context.Background(), cli.Options{Mode: cli.ModeStdioServer})
	if err == nil {
		t.Fatal("BuildHTTPHandler returned nil error, want no servers configured error")
	}
}

func TestBuildHTTPHandlerSpawnsStdioChildServers(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	env := baseEnv(true)
	env[childStdioServerEnv] = "1"
	child := proxyconfig.StdioServer{
		Command: os.Args[0],
		Env:     env,
	}

	handler, err := BuildHTTPHandler(ctx, cli.Options{
		Mode:          cli.ModeStdioServer,
		Server:        proxyconfig.NewServerSettings(proxyconfig.ServerOptions{}),
		DefaultServer: child,
		NamedServers: map[string]proxyconfig.StdioServer{
			"child": child,
		},
	})
	if err != nil {
		t.Fatalf("BuildHTTPHandler returned error: %v", err)
	}

	httpServer := httptest.NewServer(handler)
	defer httpServer.Close()

	assertEchoOverTransport(t, &mcp.StreamableClientTransport{
		Endpoint: httpServer.URL + "/mcp",
	})
	assertEchoOverTransport(t, &mcp.SSEClientTransport{
		Endpoint: httpServer.URL + "/servers/child/sse",
	})
}

func TestServeHTTPReportsResolvedAddressForRandomPort(t *testing.T) {
	seenAddr := make(chan string, 1)
	oldReport := reportListeningAddress
	reportListeningAddress = func(addr string) {
		seenAddr <- addr
	}
	t.Cleanup(func() { reportListeningAddress = oldReport })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- ServeHTTP(ctx, "127.0.0.1", 0, http.NewServeMux())
	}()

	select {
	case addr := <-seenAddr:
		if strings.HasSuffix(addr, ":0") {
			t.Fatalf("reported address = %q, want resolved random port", addr)
		}
		if !strings.HasPrefix(addr, "127.0.0.1:") {
			t.Fatalf("reported address = %q, want 127.0.0.1:<port>", addr)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for listening address")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeHTTP returned error after graceful shutdown: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for ServeHTTP to stop")
	}
}

func TestServeHTTPStopsAfterShutdownTimeoutWithActiveRequest(t *testing.T) {
	seenAddr := make(chan string, 1)
	oldReport := reportListeningAddress
	reportListeningAddress = func(addr string) {
		seenAddr <- addr
	}
	t.Cleanup(func() { reportListeningAddress = oldReport })

	oldShutdownTimeout := shutdownTimeout
	shutdownTimeout = 50 * time.Millisecond
	t.Cleanup(func() { shutdownTimeout = oldShutdownTimeout })

	requestStarted := make(chan struct{})
	blockRequest := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(requestStarted)
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-blockRequest
	})
	t.Cleanup(func() { close(blockRequest) })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- ServeHTTP(ctx, "127.0.0.1", 0, handler)
	}()

	var addr string
	select {
	case addr = <-seenAddr:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for listening address")
	}

	resp, err := http.Get("http://" + addr)
	if err != nil {
		t.Fatalf("GET active request returned error: %v", err)
	}
	defer resp.Body.Close()

	select {
	case <-requestStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for active request")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeHTTP returned error after forced shutdown: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for ServeHTTP to stop with active request")
	}
}

func TestBaseEnvDisabledReturnsEmptyMap(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_TEST_ENV", "from-process")

	got := baseEnv(false)
	if got == nil {
		t.Fatal("baseEnv(false) returned nil, want empty map")
	}
	if value, ok := got["GO_MCP_PROXY_TEST_ENV"]; ok {
		t.Fatalf("baseEnv(false)[GO_MCP_PROXY_TEST_ENV] = %q, want absent", value)
	}
}

func TestBaseEnvEnabledCopiesProcessEnvironment(t *testing.T) {
	t.Setenv("GO_MCP_PROXY_TEST_ENV", "from-process")

	got := baseEnv(true)
	if value := got["GO_MCP_PROXY_TEST_ENV"]; value != "from-process" {
		t.Fatalf("baseEnv(true)[GO_MCP_PROXY_TEST_ENV] = %q, want from-process", value)
	}
	got["GO_MCP_PROXY_TEST_ENV"] = "mutated"
	if value := baseEnv(true)["GO_MCP_PROXY_TEST_ENV"]; value != "from-process" {
		t.Fatalf("baseEnv(true) reused mutable map; value = %q", value)
	}
}

func assertEchoOverTransport(t *testing.T, transport mcp.Transport) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "runtime-test-client", Version: "v0.0.1"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("Connect returned error: %v", err)
	}
	defer session.Close()

	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools returned error: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		t.Fatalf("ListTools = %#v, want one echo tool", tools.Tools)
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	})
	if err != nil {
		t.Fatalf("CallTool returned error: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("CallTool content length = %d, want 1", len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("CallTool content type = %T, want *mcp.TextContent", result.Content[0])
	}
	if text.Text != "child echo: hello" {
		t.Fatalf("CallTool text = %q, want child echo: hello", text.Text)
	}
}

func assertHTTPUpstreamEcho(t *testing.T, transport mcp.Transport) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := mcp.NewClient(&mcp.Implementation{Name: "runtime-http-test-client", Version: "v0.0.1"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatalf("Connect returned error: %v", err)
	}
	defer session.Close()

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "echo",
		Arguments: map[string]any{"message": "hello"},
	})
	if err != nil {
		t.Fatalf("CallTool returned error: %v", err)
	}
	if len(result.Content) != 1 {
		t.Fatalf("CallTool content length = %d, want 1", len(result.Content))
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("CallTool content type = %T, want *mcp.TextContent", result.Content[0])
	}
	if text.Text != "http echo: hello" {
		t.Fatalf("CallTool text = %q, want http echo: hello", text.Text)
	}
}

func newRuntimeHTTPTestServer(t *testing.T) *mcp.Server {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "http-upstream", Version: "v0.0.1"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        "echo",
		Description: "Echo a message",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"message": map[string]any{"type": "string"},
			},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "http echo: " + args.Message}},
		}, nil
	})
	return server
}

func requireHeader(key, value string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(key) != value {
			http.Error(w, "missing required header", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func runChildStdioServer() {
	server := mcp.NewServer(&mcp.Implementation{Name: "child-stdio", Version: "v0.0.1"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        "echo",
		Description: "Echo a message",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"message": map[string]any{"type": "string"},
			},
		},
	}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var args struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &args); err != nil {
			return nil, err
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "child echo: " + args.Message}},
		}, nil
	})
	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}
