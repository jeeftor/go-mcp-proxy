package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestStatusRoute(t *testing.T) {
	handler := NewMux(map[string]*mcp.Server{
		"default": mcp.NewServer(&mcp.Implementation{Name: "default", Version: "v0.0.1"}, nil),
		"fetch":   mcp.NewServer(&mcp.Implementation{Name: "fetch", Version: "v0.0.1"}, nil),
	}, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusOK)
	}

	var body struct {
		APILastActivity string            `json:"api_last_activity"`
		ServerInstances map[string]string `json:"server_instances"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if body.APILastActivity == "" {
		t.Fatal("api_last_activity is empty")
	}
	if body.ServerInstances["default"] != "configured" || body.ServerInstances["fetch"] != "configured" {
		t.Fatalf("server_instances = %#v", body.ServerInstances)
	}
}

func TestStatusActivityUpdatesAfterMCPRequest(t *testing.T) {
	handler := NewMux(map[string]*mcp.Server{
		"default": mcp.NewServer(&mcp.Implementation{Name: "default", Version: "v0.0.1"}, nil),
	}, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{}))

	before := readStatus(t, handler).APILastActivity
	time.Sleep(time.Millisecond)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	handler.ServeHTTP(rec, req)

	after := readStatus(t, handler).APILastActivity
	if after == before {
		t.Fatalf("api_last_activity did not change after MCP request: %q", after)
	}
}

func TestCORSMiddleware(t *testing.T) {
	handler := NewMux(nil, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{
		AllowOrigins:  []string{"https://example.com"},
		ExposeHeaders: []string{"Header-One", "Header-Two"},
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", "POST")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "https://example.com" {
		t.Fatalf("Access-Control-Allow-Origin = %q", got)
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "Header-One, Header-Two" {
		t.Fatalf("Access-Control-Expose-Headers = %q", got)
	}
	if got := rec.Header().Values("Vary"); !containsHeaderValue(got, "Origin") {
		t.Fatalf("Vary = %#v, want Origin", got)
	}
}

func TestCORSRejectsDisallowedPreflightOrigin(t *testing.T) {
	handler := NewMux(nil, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{
		AllowOrigins: []string{"https://example.com"},
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/mcp", nil)
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want empty", got)
	}
}

func TestCORSDoesNotInterceptNonCORSOptions(t *testing.T) {
	handler := NewMux(nil, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{
		AllowOrigins: []string{"https://example.com"},
	}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodOptions, "/status", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code == http.StatusNoContent {
		t.Fatal("non-CORS OPTIONS was intercepted as preflight")
	}
}

func readStatus(t *testing.T, handler http.Handler) statusPayload {
	t.Helper()

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/status", nil)
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d, want %d", rec.Code, http.StatusOK)
	}
	var body statusPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	return body
}

func containsHeaderValue(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestMCPPathWithoutSlashDoesNotRedirect(t *testing.T) {
	handler := NewMux(map[string]*mcp.Server{
		"default": mcp.NewServer(&mcp.Implementation{Name: "default", Version: "v0.0.1"}, nil),
	}, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{}))

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/mcp", nil)
	handler.ServeHTTP(rec, req)

	if rec.Code == http.StatusMovedPermanently || rec.Code == http.StatusTemporaryRedirect || rec.Code == http.StatusPermanentRedirect {
		t.Fatalf("/mcp redirected with status %d", rec.Code)
	}
}

func TestNamedSSEAdvertisesNamedEndpoint(t *testing.T) {
	handler := NewMux(map[string]*mcp.Server{
		"fetch": mcp.NewServer(&mcp.Implementation{Name: "fetch", Version: "v0.0.1"}, nil),
	}, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{}))
	server := httptest.NewServer(handler)
	defer server.Close()

	resp, err := server.Client().Get(server.URL + "/servers/fetch/sse")
	if err != nil {
		t.Fatalf("GET /servers/fetch/sse returned error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status code = %d, want %d", resp.StatusCode, http.StatusOK)
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			endpoint := strings.TrimPrefix(line, "data: ")
			if !strings.HasPrefix(endpoint, "/servers/fetch/sse?sessionid=") {
				t.Fatalf("advertised SSE endpoint = %q, want named /servers/fetch/sse endpoint", endpoint)
			}
			return
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("reading SSE response failed: %v", err)
	}
	t.Fatal("SSE endpoint event data was not received")
}

func TestStreamableHTTPRoutes(t *testing.T) {
	for _, stateless := range []bool{false, true} {
		for _, tc := range []struct {
			name    string
			servers map[string]*mcp.Server
			path    string
		}{
			{
				name: "default without trailing slash",
				servers: map[string]*mcp.Server{
					"default": newStreamableTestServer(t, "default"),
				},
				path: "/mcp",
			},
			{
				name: "default with trailing slash",
				servers: map[string]*mcp.Server{
					"default": newStreamableTestServer(t, "default"),
				},
				path: "/mcp/",
			},
			{
				name: "named without trailing slash",
				servers: map[string]*mcp.Server{
					"fetch": newStreamableTestServer(t, "fetch"),
				},
				path: "/servers/fetch/mcp",
			},
			{
				name: "named with trailing slash",
				servers: map[string]*mcp.Server{
					"fetch": newStreamableTestServer(t, "fetch"),
				},
				path: "/servers/fetch/mcp/",
			},
		} {
			t.Run(fmt.Sprintf("%s stateless=%v", tc.name, stateless), func(t *testing.T) {
				handler := NewMux(tc.servers, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{
					Stateless: stateless,
				}))
				httpServer := httptest.NewServer(handler)
				defer httpServer.Close()

				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()

				client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
				session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
					Endpoint: httpServer.URL + tc.path,
				}, nil)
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
				if text.Text != "echo: hello" {
					t.Fatalf("CallTool text = %q, want echo: hello", text.Text)
				}
			})
		}
	}
}

func TestSSERoutes(t *testing.T) {
	for _, tc := range []struct {
		name    string
		servers map[string]*mcp.Server
		path    string
	}{
		{
			name: "default",
			servers: map[string]*mcp.Server{
				"default": newStreamableTestServer(t, "default"),
			},
			path: "/sse",
		},
		{
			name: "named",
			servers: map[string]*mcp.Server{
				"fetch": newStreamableTestServer(t, "fetch"),
			},
			path: "/servers/fetch/sse",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			handler := NewMux(tc.servers, proxyconfig.NewServerSettings(proxyconfig.ServerOptions{}))
			httpServer := httptest.NewServer(handler)
			defer httpServer.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()

			client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
			session, err := client.Connect(ctx, &mcp.SSEClientTransport{
				Endpoint: httpServer.URL + tc.path,
			}, nil)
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
			if text.Text != "echo: hello" {
				t.Fatalf("CallTool text = %q, want echo: hello", text.Text)
			}
		})
	}
}

func newStreamableTestServer(t *testing.T, name string) *mcp.Server {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: name, Version: "v0.0.1"}, nil)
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
			t.Fatalf("json.Unmarshal arguments failed: %v", err)
		}
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: "echo: " + args.Message}},
		}, nil
	})
	return server
}
