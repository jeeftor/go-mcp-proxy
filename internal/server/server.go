package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type statusPayload struct {
	APILastActivity string            `json:"api_last_activity"`
	ServerInstances map[string]string `json:"server_instances"`
}

type statusState struct {
	mu      sync.Mutex
	payload statusPayload
}

func NewMux(servers map[string]*mcp.Server, settings proxyconfig.ServerSettings) http.Handler {
	mux := http.NewServeMux()
	status := &statusState{payload: statusPayload{
		APILastActivity: time.Now().UTC().Format(time.RFC3339Nano),
		ServerInstances: map[string]string{},
	}}

	for name, srv := range servers {
		status.setServerInstance(name, "configured")
		if name == "default" {
			mountServer(mux, "", srv, settings, status.touch)
			continue
		}
		mountServer(mux, "/servers/"+name, srv, settings, status.touch)
	}

	mux.HandleFunc("/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(status.snapshot())
	})

	var handler http.Handler = mux
	if len(settings.AllowOrigins) > 0 {
		handler = withCORS(handler, settings)
	}
	return handler
}

func (s *statusState) setServerInstance(name, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payload.ServerInstances[name] = status
}

func (s *statusState) touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.payload.APILastActivity = time.Now().UTC().Format(time.RFC3339Nano)
}

func (s *statusState) snapshot() statusPayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload := statusPayload{
		APILastActivity: s.payload.APILastActivity,
		ServerInstances: make(map[string]string, len(s.payload.ServerInstances)),
	}
	for name, status := range s.payload.ServerInstances {
		payload.ServerInstances[name] = status
	}
	return payload
}

func mountServer(mux *http.ServeMux, prefix string, srv *mcp.Server, settings proxyconfig.ServerSettings, touch func()) {
	streamable := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server {
		return srv
	}, &mcp.StreamableHTTPOptions{
		Stateless:    settings.Stateless,
		JSONResponse: true,
	})
	sse := mcp.NewSSEHandler(func(*http.Request) *mcp.Server {
		return srv
	}, &mcp.SSEOptions{})

	mux.Handle(prefix+"/mcp/", withActivity(touch, http.StripPrefix(prefix, streamable)))
	mux.Handle(prefix+"/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		touch()
		r2 := r.Clone(r.Context())
		r2.URL.Path = prefix + "/mcp/"
		if r2.URL.RawPath != "" {
			r2.URL.RawPath = strings.TrimSuffix(r2.URL.RawPath, "/") + "/"
		}
		http.StripPrefix(prefix, streamable).ServeHTTP(w, r2)
	}))
	mux.Handle(prefix+"/sse", withActivity(touch, sse))
	mux.Handle(prefix+"/messages/", withActivity(touch, http.StripPrefix(prefix, sse)))
}

func withActivity(touch func(), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		touch()
		next.ServeHTTP(w, r)
	})
}

func withCORS(next http.Handler, settings proxyconfig.ServerSettings) http.Handler {
	origins := make(map[string]struct{}, len(settings.AllowOrigins))
	allowAny := false
	for _, origin := range settings.AllowOrigins {
		if origin == "*" {
			allowAny = true
		}
		origins[origin] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		isPreflight := r.Method == http.MethodOptions && origin != "" && r.Header.Get("Access-Control-Request-Method") != ""
		originAllowed := false
		switch {
		case allowAny:
			w.Header().Set("Access-Control-Allow-Origin", "*")
			originAllowed = true
		case origin != "":
			w.Header().Add("Vary", "Origin")
			if _, ok := origins[origin]; ok {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				originAllowed = true
			}
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Methods", "*")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			w.Header().Set("Access-Control-Expose-Headers", strings.Join(settings.ExposeHeaders, ", "))
		}
		if isPreflight {
			if !originAllowed {
				http.Error(w, "Disallowed CORS origin", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
