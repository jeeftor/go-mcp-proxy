package mcpproxy

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Options struct {
	Name           string
	Version        string
	ProgressRouter *ProgressRouter
}

func New(ctx context.Context, upstream *mcp.ClientSession, opts Options) (*mcp.Server, error) {
	if opts.Name == "" {
		opts.Name = "go-mcp-proxy"
	}

	implementation := &mcp.Implementation{Name: opts.Name, Version: opts.Version}
	instructions := ""
	capabilities := &mcp.ServerCapabilities{}
	if initResult := upstream.InitializeResult(); initResult != nil {
		if initResult.ServerInfo != nil {
			implementation = initResult.ServerInfo
		}
		instructions = initResult.Instructions
		if initResult.Capabilities != nil {
			capabilities = initResult.Capabilities
		}
	}

	server := mcp.NewServer(implementation, &mcp.ServerOptions{
		Instructions: instructions,
		Capabilities: capabilities,
		CompletionHandler: func(ctx context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
			return upstream.Complete(ctx, req.Params)
		},
		SubscribeHandler: func(ctx context.Context, req *mcp.SubscribeRequest) error {
			return upstream.Subscribe(ctx, req.Params)
		},
		UnsubscribeHandler: func(ctx context.Context, req *mcp.UnsubscribeRequest) error {
			return upstream.Unsubscribe(ctx, req.Params)
		},
		ProgressNotificationHandler: func(ctx context.Context, req *mcp.ProgressNotificationServerRequest) {
			_ = upstream.NotifyProgress(ctx, req.Params)
		},
	})
	addLoggingForwarder(server, upstream, capabilities)
	if err := addToolForwarders(ctx, server, upstream, capabilities, opts.ProgressRouter); err != nil {
		return nil, err
	}
	if err := addPromptForwarders(ctx, server, upstream, capabilities); err != nil {
		return nil, err
	}
	if err := addResourceForwarders(ctx, server, upstream, capabilities); err != nil {
		return nil, err
	}
	return server, nil
}

func addLoggingForwarder(server *mcp.Server, upstream *mcp.ClientSession, capabilities *mcp.ServerCapabilities) {
	if capabilities == nil || capabilities.Logging == nil {
		return
	}

	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if err != nil || method != "logging/setLevel" {
				return result, err
			}
			params, ok := req.GetParams().(*mcp.SetLoggingLevelParams)
			if !ok {
				return result, nil
			}
			if err := upstream.SetLoggingLevel(ctx, params); err != nil {
				return nil, err
			}
			return result, nil
		}
	})
}

func addToolForwarders(_ context.Context, server *mcp.Server, upstream *mcp.ClientSession, capabilities *mcp.ServerCapabilities, progressRouter *ProgressRouter) error {
	if capabilities == nil || capabilities.Tools == nil {
		return nil
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case "tools/list":
				params, _ := req.GetParams().(*mcp.ListToolsParams)
				return upstream.ListTools(ctx, params)
			case "tools/call":
				callReq, ok := req.(*mcp.CallToolRequest)
				if !ok {
					return next(ctx, method, req)
				}
				params := &mcp.CallToolParams{
					Name:      callReq.Params.Name,
					Arguments: callReq.Params.Arguments,
					Meta:      cloneMeta(callReq.Params.Meta),
				}
				cleanup := progressRouter.RegisterToolCall(callReq, params)
				defer cleanup()

				result, err := upstream.CallTool(ctx, params)
				if err != nil {
					return &mcp.CallToolResult{
						Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}},
						IsError: true,
					}, nil
				}
				return result, nil
			default:
				return next(ctx, method, req)
			}
		}
	})
	return nil
}

func addPromptForwarders(_ context.Context, server *mcp.Server, upstream *mcp.ClientSession, capabilities *mcp.ServerCapabilities) error {
	if capabilities == nil || capabilities.Prompts == nil {
		return nil
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case "prompts/list":
				params, _ := req.GetParams().(*mcp.ListPromptsParams)
				return upstream.ListPrompts(ctx, params)
			case "prompts/get":
				params, _ := req.GetParams().(*mcp.GetPromptParams)
				return upstream.GetPrompt(ctx, params)
			default:
				return next(ctx, method, req)
			}
		}
	})
	return nil
}

func addResourceForwarders(_ context.Context, server *mcp.Server, upstream *mcp.ClientSession, capabilities *mcp.ServerCapabilities) error {
	if capabilities == nil || capabilities.Resources == nil {
		return nil
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			switch method {
			case "resources/list":
				params, _ := req.GetParams().(*mcp.ListResourcesParams)
				return upstream.ListResources(ctx, params)
			case "resources/templates/list":
				params, _ := req.GetParams().(*mcp.ListResourceTemplatesParams)
				return upstream.ListResourceTemplates(ctx, params)
			case "resources/read":
				params, _ := req.GetParams().(*mcp.ReadResourceParams)
				return upstream.ReadResource(ctx, params)
			default:
				return next(ctx, method, req)
			}
		}
	})
	return nil
}
