package mcpproxy

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const progressRouteRetention = 30 * time.Second

type ProgressRouter struct {
	nextID atomic.Uint64

	mu     sync.Mutex
	routes map[string]progressRoute
}

type progressRoute struct {
	session       *mcp.ServerSession
	originalToken any
}

func NewProgressRouter() *ProgressRouter {
	return &ProgressRouter{routes: map[string]progressRoute{}}
}

func (r *ProgressRouter) ClientOptions() *mcp.ClientOptions {
	if r == nil {
		return nil
	}
	return &mcp.ClientOptions{
		ProgressNotificationHandler: r.handleProgress,
	}
}

func (r *ProgressRouter) RegisterToolCall(req *mcp.CallToolRequest, params *mcp.CallToolParams) func() {
	if r == nil || req == nil || req.Params == nil || params == nil {
		return func() {}
	}
	originalToken := req.Params.GetProgressToken()
	if originalToken == nil {
		return func() {}
	}

	proxyToken := fmt.Sprintf("go-mcp-proxy-progress-%d", r.nextID.Add(1))
	params.SetProgressToken(proxyToken)

	r.mu.Lock()
	r.routes[proxyToken] = progressRoute{
		session:       req.Session,
		originalToken: originalToken,
	}
	r.mu.Unlock()

	return func() {
		time.AfterFunc(progressRouteRetention, func() {
			r.mu.Lock()
			delete(r.routes, proxyToken)
			r.mu.Unlock()
		})
	}
}

func (r *ProgressRouter) handleProgress(ctx context.Context, req *mcp.ProgressNotificationClientRequest) {
	if r == nil || req == nil || req.Params == nil {
		return
	}
	proxyToken, ok := req.Params.ProgressToken.(string)
	if !ok {
		return
	}

	r.mu.Lock()
	route, ok := r.routes[proxyToken]
	r.mu.Unlock()
	if !ok || route.session == nil {
		return
	}

	params := *req.Params
	params.Meta = cloneMeta(req.Params.Meta)
	params.ProgressToken = route.originalToken
	_ = route.session.NotifyProgress(ctx, &params)
}

func cloneMeta(meta mcp.Meta) mcp.Meta {
	if len(meta) == 0 {
		return nil
	}
	out := make(mcp.Meta, len(meta))
	for key, value := range meta {
		out[key] = value
	}
	return out
}
