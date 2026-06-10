package mcpproxy

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestProxyForwardsTools(t *testing.T) {
	ctx := context.Background()

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "v0.0.1"}, nil)
	upstreamServer.AddTool(&mcp.Tool{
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
			Content: []mcp.Content{&mcp.TextContent{Text: "Echo: " + args.Message}},
		}, nil
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	tools, err := downstreamSession.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools returned error: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		t.Fatalf("ListTools = %#v, want one echo tool", tools.Tools)
	}

	result, err := downstreamSession.CallTool(ctx, &mcp.CallToolParams{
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
	if text.Text != "Echo: hello" {
		t.Fatalf("CallTool text = %q, want %q", text.Text, "Echo: hello")
	}
}

func TestProxyListsToolsDynamically(t *testing.T) {
	ctx := context.Background()

	currentTool := &mcp.Tool{
		Name:        "one",
		Description: "First tool",
		InputSchema: map[string]any{
			"type": "object",
		},
	}
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}}},
	)
	upstreamServer.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "tools/list" {
				return &mcp.ListToolsResult{Tools: []*mcp.Tool{currentTool}}, nil
			}
			return next(ctx, method, req)
		}
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	currentTool = &mcp.Tool{
		Name:        "two",
		Description: "Second tool",
		InputSchema: map[string]any{
			"type": "object",
		},
	}
	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	tools, err := downstreamSession.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools returned error: %v", err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "two" {
		t.Fatalf("ListTools = %#v, want current tool two", tools.Tools)
	}
}

func TestProxyMirrorsUpstreamInitializeResult(t *testing.T) {
	ctx := context.Background()

	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream-server", Title: "Upstream Server", Version: "v1.2.3"},
		&mcp.ServerOptions{
			Instructions: "Use upstream instructions.",
			Capabilities: &mcp.ServerCapabilities{},
		},
	)
	upstreamServer.AddTool(&mcp.Tool{
		Name:        "ping",
		Description: "Ping",
		InputSchema: map[string]any{
			"type": "object",
		},
	}, func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{}, nil
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy-server", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	initResult := downstreamSession.InitializeResult()
	if initResult.ServerInfo.Name != "upstream-server" {
		t.Fatalf("ServerInfo.Name = %q, want upstream-server", initResult.ServerInfo.Name)
	}
	if initResult.ServerInfo.Title != "Upstream Server" {
		t.Fatalf("ServerInfo.Title = %q, want Upstream Server", initResult.ServerInfo.Title)
	}
	if initResult.ServerInfo.Version != "v1.2.3" {
		t.Fatalf("ServerInfo.Version = %q, want v1.2.3", initResult.ServerInfo.Version)
	}
	if initResult.Instructions != "Use upstream instructions." {
		t.Fatalf("Instructions = %q, want upstream instructions", initResult.Instructions)
	}
	if initResult.Capabilities.Logging != nil {
		t.Fatalf("Capabilities.Logging = %#v, want nil", initResult.Capabilities.Logging)
	}
	if initResult.Capabilities.Tools == nil {
		t.Fatal("Capabilities.Tools is nil, want proxied tools capability")
	}
}

func TestProxyForwardsSetLoggingLevel(t *testing.T) {
	ctx := context.Background()

	var gotLevel mcp.LoggingLevel
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Logging: &mcp.LoggingCapabilities{}}},
	)
	upstreamServer.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "logging/setLevel" {
				params, ok := req.GetParams().(*mcp.SetLoggingLevelParams)
				if !ok {
					t.Fatalf("logging/setLevel params type = %T, want *mcp.SetLoggingLevelParams", req.GetParams())
				}
				gotLevel = params.Level
			}
			return next(ctx, method, req)
		}
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	if err := downstreamSession.SetLoggingLevel(ctx, &mcp.SetLoggingLevelParams{Level: "warning"}); err != nil {
		t.Fatalf("SetLoggingLevel returned error: %v", err)
	}
	if gotLevel != "warning" {
		t.Fatalf("upstream logging level = %q, want warning", gotLevel)
	}
}

func TestProxyForwardsUpstreamToolProgress(t *testing.T) {
	ctx := context.Background()

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "v0.0.1"}, nil)
	upstreamServer.AddTool(&mcp.Tool{
		Name:        "slow",
		Description: "Slow tool",
		InputSchema: map[string]any{
			"type": "object",
		},
	}, func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		token := req.Params.GetProgressToken()
		if token == nil {
			t.Fatal("upstream tool did not receive a progress token")
		}
		if token == "client-token" {
			t.Fatal("upstream tool received the downstream token; want proxy token")
		}
		if err := req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
			ProgressToken: token,
			Progress:      2,
			Total:         5,
			Message:       "working",
		}); err != nil {
			t.Fatalf("NotifyProgress returned error: %v", err)
		}
		return &mcp.CallToolResult{}, nil
	})

	router := NewProgressRouter()
	upstreamClientSession := connectClientToServerWithOptions(t, ctx, upstreamServer, router.ClientOptions())
	proxyServer, err := New(ctx, upstreamClientSession, Options{
		Name:           "proxy",
		Version:        "v0.0.1",
		ProgressRouter: router,
	})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	progress := make(chan *mcp.ProgressNotificationParams, 1)
	downstreamClientOptions := &mcp.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationClientRequest) {
			progress <- req.Params
		},
	}
	downstreamSession := connectClientToServerWithOptions(t, ctx, proxyServer, downstreamClientOptions)
	if _, err := downstreamSession.CallTool(ctx, &mcp.CallToolParams{
		Name: "slow",
		Meta: mcp.Meta{"progressToken": "client-token"},
	}); err != nil {
		t.Fatalf("CallTool returned error: %v", err)
	}

	select {
	case got := <-progress:
		if got.ProgressToken != "client-token" {
			t.Fatalf("ProgressToken = %v, want client-token", got.ProgressToken)
		}
		if got.Progress != 2 || got.Total != 5 || got.Message != "working" {
			t.Fatalf("progress = %#v, want 2/5 working", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for progress notification")
	}
}

func TestProxyForwardsDownstreamProgressNotifications(t *testing.T) {
	ctx := context.Background()

	progress := make(chan *mcp.ProgressNotificationParams, 1)
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{
			ProgressNotificationHandler: func(_ context.Context, req *mcp.ProgressNotificationServerRequest) {
				progress <- req.Params
			},
		},
	)

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	if err := downstreamSession.NotifyProgress(ctx, &mcp.ProgressNotificationParams{
		ProgressToken: "token",
		Progress:      3,
		Total:         7,
		Message:       "from downstream",
	}); err != nil {
		t.Fatalf("NotifyProgress returned error: %v", err)
	}

	select {
	case got := <-progress:
		if got.ProgressToken != "token" || got.Progress != 3 || got.Total != 7 || got.Message != "from downstream" {
			t.Fatalf("progress = %#v, want downstream progress", got)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for upstream progress notification")
	}
}

func TestProxyForwardsCompletion(t *testing.T) {
	ctx := context.Background()

	var got *mcp.CompleteParams
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{
			CompletionHandler: func(_ context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
				got = req.Params
				return &mcp.CompleteResult{
					Completion: mcp.CompletionResultDetails{
						Values: []string{"alpha", "alpine"},
						Total:  2,
					},
				}, nil
			},
		},
	)

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	params := &mcp.CompleteParams{
		Ref:      &mcp.CompleteReference{Type: "ref/prompt", Name: "prompt"},
		Argument: mcp.CompleteParamsArgument{Name: "name", Value: "al"},
		Context:  &mcp.CompleteContext{Arguments: map[string]string{"kind": "test"}},
	}
	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	result, err := downstreamSession.Complete(ctx, params)
	if err != nil {
		t.Fatalf("Complete returned error: %v", err)
	}
	if got == nil || got.Ref.Name != "prompt" || got.Argument.Value != "al" || got.Context.Arguments["kind"] != "test" {
		t.Fatalf("upstream Complete params = %#v", got)
	}
	if len(result.Completion.Values) != 2 || result.Completion.Values[0] != "alpha" {
		t.Fatalf("Complete result = %#v", result.Completion)
	}
}

func TestProxyForwardsPrompts(t *testing.T) {
	ctx := context.Background()

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "v0.0.1"}, nil)
	upstreamServer.AddPrompt(&mcp.Prompt{Name: "summary", Description: "Summarize text"}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		return &mcp.GetPromptResult{
			Description: "prompt for " + req.Params.Name,
			Messages:    []*mcp.PromptMessage{},
		}, nil
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	prompts, err := downstreamSession.ListPrompts(ctx, &mcp.ListPromptsParams{})
	if err != nil {
		t.Fatalf("ListPrompts returned error: %v", err)
	}
	if len(prompts.Prompts) != 1 || prompts.Prompts[0].Name != "summary" {
		t.Fatalf("ListPrompts = %#v, want one summary prompt", prompts.Prompts)
	}

	result, err := downstreamSession.GetPrompt(ctx, &mcp.GetPromptParams{Name: "summary"})
	if err != nil {
		t.Fatalf("GetPrompt returned error: %v", err)
	}
	if result.Description != "prompt for summary" {
		t.Fatalf("GetPrompt description = %q", result.Description)
	}
}

func TestProxyListsPromptsDynamically(t *testing.T) {
	ctx := context.Background()

	currentPrompt := &mcp.Prompt{Name: "one", Description: "First prompt"}
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Prompts: &mcp.PromptCapabilities{}}},
	)
	upstreamServer.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "prompts/list" {
				return &mcp.ListPromptsResult{Prompts: []*mcp.Prompt{currentPrompt}}, nil
			}
			return next(ctx, method, req)
		}
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	currentPrompt = &mcp.Prompt{Name: "two", Description: "Second prompt"}
	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	prompts, err := downstreamSession.ListPrompts(ctx, &mcp.ListPromptsParams{})
	if err != nil {
		t.Fatalf("ListPrompts returned error: %v", err)
	}
	if len(prompts.Prompts) != 1 || prompts.Prompts[0].Name != "two" {
		t.Fatalf("ListPrompts = %#v, want current prompt two", prompts.Prompts)
	}
}

func TestProxyForwardsResources(t *testing.T) {
	ctx := context.Background()

	upstreamServer := mcp.NewServer(&mcp.Implementation{Name: "upstream", Version: "v0.0.1"}, nil)
	upstreamServer.AddResource(&mcp.Resource{
		URI:      "test://resource",
		Name:     "resource",
		MIMEType: "text/plain",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{
			Contents: []*mcp.ResourceContents{{
				URI:  req.Params.URI,
				Text: "resource body",
			}},
		}, nil
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	resources, err := downstreamSession.ListResources(ctx, &mcp.ListResourcesParams{})
	if err != nil {
		t.Fatalf("ListResources returned error: %v", err)
	}
	if len(resources.Resources) != 1 || resources.Resources[0].URI != "test://resource" {
		t.Fatalf("ListResources = %#v, want one test resource", resources.Resources)
	}

	result, err := downstreamSession.ReadResource(ctx, &mcp.ReadResourceParams{URI: "test://resource"})
	if err != nil {
		t.Fatalf("ReadResource returned error: %v", err)
	}
	if len(result.Contents) != 1 || result.Contents[0].Text != "resource body" {
		t.Fatalf("ReadResource = %#v, want resource body", result.Contents)
	}
}

func TestProxyForwardsResourceTemplates(t *testing.T) {
	ctx := context.Background()

	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Resources: &mcp.ResourceCapabilities{}}},
	)
	upstreamServer.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "resources/templates/list" {
				return &mcp.ListResourceTemplatesResult{
					ResourceTemplates: []*mcp.ResourceTemplate{{
						URITemplate: "test://{id}",
						Name:        "template",
					}},
				}, nil
			}
			return next(ctx, method, req)
		}
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	templates, err := downstreamSession.ListResourceTemplates(ctx, &mcp.ListResourceTemplatesParams{})
	if err != nil {
		t.Fatalf("ListResourceTemplates returned error: %v", err)
	}
	if len(templates.ResourceTemplates) != 1 || templates.ResourceTemplates[0].URITemplate != "test://{id}" {
		t.Fatalf("ListResourceTemplates = %#v", templates.ResourceTemplates)
	}
}

func TestProxyForwardsResourceSubscriptions(t *testing.T) {
	ctx := context.Background()

	var subscribedURI string
	var unsubscribedURI string
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{
			SubscribeHandler: func(_ context.Context, req *mcp.SubscribeRequest) error {
				subscribedURI = req.Params.URI
				return nil
			},
			UnsubscribeHandler: func(_ context.Context, req *mcp.UnsubscribeRequest) error {
				unsubscribedURI = req.Params.URI
				return nil
			},
		},
	)

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	if err := downstreamSession.Subscribe(ctx, &mcp.SubscribeParams{URI: "test://resource"}); err != nil {
		t.Fatalf("Subscribe returned error: %v", err)
	}
	if err := downstreamSession.Unsubscribe(ctx, &mcp.UnsubscribeParams{URI: "test://resource"}); err != nil {
		t.Fatalf("Unsubscribe returned error: %v", err)
	}
	if subscribedURI != "test://resource" {
		t.Fatalf("subscribedURI = %q, want test://resource", subscribedURI)
	}
	if unsubscribedURI != "test://resource" {
		t.Fatalf("unsubscribedURI = %q, want test://resource", unsubscribedURI)
	}
}

func TestProxyListsResourcesDynamically(t *testing.T) {
	ctx := context.Background()

	currentResource := &mcp.Resource{URI: "test://one", Name: "one"}
	upstreamServer := mcp.NewServer(
		&mcp.Implementation{Name: "upstream", Version: "v0.0.1"},
		&mcp.ServerOptions{Capabilities: &mcp.ServerCapabilities{Resources: &mcp.ResourceCapabilities{}}},
	)
	upstreamServer.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method == "resources/list" {
				return &mcp.ListResourcesResult{Resources: []*mcp.Resource{currentResource}}, nil
			}
			return next(ctx, method, req)
		}
	})

	upstreamClientSession := connectClientToServer(t, ctx, upstreamServer)
	proxyServer, err := New(ctx, upstreamClientSession, Options{Name: "proxy", Version: "v0.0.1"})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	currentResource = &mcp.Resource{URI: "test://two", Name: "two"}
	downstreamSession := connectClientToServer(t, ctx, proxyServer)
	resources, err := downstreamSession.ListResources(ctx, &mcp.ListResourcesParams{})
	if err != nil {
		t.Fatalf("ListResources returned error: %v", err)
	}
	if len(resources.Resources) != 1 || resources.Resources[0].URI != "test://two" {
		t.Fatalf("ListResources = %#v, want current resource two", resources.Resources)
	}
}

func connectClientToServer(t *testing.T, ctx context.Context, server *mcp.Server) *mcp.ClientSession {
	t.Helper()

	return connectClientToServerWithOptions(t, ctx, server, nil)
}

func connectClientToServerWithOptions(t *testing.T, ctx context.Context, server *mcp.Server, opts *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("server.Connect failed: %v", err)
	}
	t.Cleanup(func() { serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "v0.0.1"}, opts)
	clientSession, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("client.Connect failed: %v", err)
	}
	t.Cleanup(func() { clientSession.Close() })
	return clientSession
}
