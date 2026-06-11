package httpclient

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
)

func TestNewClientUsesUpstreamDefaults(t *testing.T) {
	final := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer final.Close()

	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, final.URL, http.StatusFound)
	}))
	defer redirect.Close()

	client, err := NewClient(Config{})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	if client.Timeout != 30*time.Second {
		t.Fatalf("client.Timeout = %s, want 30s", client.Timeout)
	}

	resp, err := client.Get(redirect.URL)
	if err != nil {
		t.Fatalf("client.Get() error = %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusNoContent)
	}
}

func TestNewClientVerifySSLModes(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	for _, verifySSL := range []proxyconfig.VerifySSL{
		{Mode: proxyconfig.VerifySSLDefault},
		{Mode: proxyconfig.VerifySSLEnabled},
	} {
		client, err := NewClient(Config{VerifySSL: verifySSL})
		if err != nil {
			t.Fatalf("NewClient(%#v) error = %v", verifySSL, err)
		}

		resp, err := client.Get(server.URL)
		if err == nil {
			resp.Body.Close()
			t.Fatalf("client.Get() with %s succeeded; want TLS verification failure", verifySSL.Mode)
		}
	}

	disabled, err := NewClient(Config{VerifySSL: proxyconfig.VerifySSL{Mode: proxyconfig.VerifySSLDisabled}})
	if err != nil {
		t.Fatalf("NewClient(disabled) error = %v", err)
	}
	resp, err := disabled.Get(server.URL)
	if err != nil {
		t.Fatalf("client.Get() with disabled verification error = %v", err)
	}
	resp.Body.Close()

	caPath := writeCertificateBundle(t, server.Certificate())
	withBundle, err := NewClient(Config{VerifySSL: proxyconfig.VerifySSL{
		Mode:         proxyconfig.VerifySSLCABundle,
		CABundlePath: caPath,
	}})
	if err != nil {
		t.Fatalf("NewClient(ca bundle) error = %v", err)
	}
	resp, err = withBundle.Get(server.URL)
	if err != nil {
		t.Fatalf("client.Get() with CA bundle error = %v", err)
	}
	resp.Body.Close()
}

func TestNewClientUsesInlineCABundlePEM(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := NewClient(Config{VerifySSL: proxyconfig.VerifySSL{
		Mode:        proxyconfig.VerifySSLCABundlePEM,
		CABundlePEM: certificateBundlePEM(server.Certificate()),
	}})
	if err != nil {
		t.Fatalf("NewClient(inline CA bundle) error = %v", err)
	}

	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("client.Get() with inline CA bundle error = %v", err)
	}
	resp.Body.Close()
}

func TestNewClientAppliesHeadersWithRoundTripper(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Test"); got != "from-config" {
			t.Fatalf("X-Test = %q, want from-config", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer abc123" {
			t.Fatalf("Authorization = %q, want bearer token", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := NewClient(Config{
		Headers: map[string]string{
			"Authorization": "Basic original",
			"X-Test":        "from-config",
		},
		AccessToken: "abc123",
	})
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("client.Get() error = %v", err)
	}
	resp.Body.Close()
}

func TestBearerTokenHeaderOverlay(t *testing.T) {
	base := map[string]string{
		"Authorization": "Basic original",
		"X-Test":        "value",
	}

	withoutToken := HeadersWithBearerToken(base, "")
	if withoutToken["Authorization"] != "Basic original" {
		t.Fatalf("Authorization without token = %q, want original", withoutToken["Authorization"])
	}

	withToken := HeadersWithBearerToken(base, "abc123")
	if withToken["Authorization"] != "Bearer abc123" {
		t.Fatalf("Authorization with token = %q, want bearer token", withToken["Authorization"])
	}
	if base["Authorization"] != "Basic original" {
		t.Fatalf("base Authorization = %q, want unchanged", base["Authorization"])
	}
}

func TestRedactSensitiveHeaders(t *testing.T) {
	headers := map[string]string{
		"Authorization":           "Bearer secret",
		"CF-Access-Client-Secret": "cloudflare-secret",
		"Cookie":                  "session=secret",
		"X-Api-Key":               "api-secret",
		"X-Trace":                 "safe",
	}

	got := RedactSensitiveHeaders(headers)
	for _, key := range []string{"Authorization", "CF-Access-Client-Secret", "Cookie", "X-Api-Key"} {
		if got[key] != RedactedHeaderValue {
			t.Fatalf("%s = %q, want redacted", key, got[key])
		}
	}
	if got["X-Trace"] != "safe" {
		t.Fatalf("X-Trace = %q, want safe", got["X-Trace"])
	}
	if headers["Authorization"] != "Bearer secret" {
		t.Fatalf("input Authorization = %q, want unchanged", headers["Authorization"])
	}
}

func TestNewClientOAuthClientCredentials(t *testing.T) {
	var tokenRequested bool
	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenRequested = true
		if r.Method != http.MethodPost {
			t.Fatalf("token method = %s, want POST", r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("ParseForm failed: %v", err)
		}
		if got := r.Form.Get("grant_type"); got != "client_credentials" {
			t.Fatalf("grant_type = %q, want client_credentials", got)
		}
		clientID, clientSecret, ok := r.BasicAuth()
		if !ok {
			clientID = r.Form.Get("client_id")
			clientSecret = r.Form.Get("client_secret")
		}
		if clientID != "client-id" || clientSecret != "client-secret" {
			t.Fatalf("client credentials = (%q, %q, basic=%v)", clientID, clientSecret, ok)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "oauth-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	}))
	defer tokenServer.Close()

	resourceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer oauth-token" {
			t.Fatalf("Authorization = %q, want OAuth bearer token", got)
		}
		if got := r.Header.Get("X-Test"); got != "value" {
			t.Fatalf("X-Test = %q, want value", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer resourceServer.Close()

	client, err := NewClient(Config{
		Headers: map[string]string{"X-Test": "value"},
		OAuth: OAuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenURL:     tokenServer.URL,
		},
	})
	if err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	resp, err := client.Get(resourceServer.URL)
	if err != nil {
		t.Fatalf("client.Get returned error: %v", err)
	}
	resp.Body.Close()
	if !tokenRequested {
		t.Fatal("token endpoint was not requested")
	}
}

func TestNewClientOAuthUsesConfiguredTLSForTokenEndpoint(t *testing.T) {
	tokenServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "oauth-token",
			"token_type":   "Bearer",
			"expires_in":   3600,
		})
	}))
	defer tokenServer.Close()

	resourceServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer oauth-token" {
			t.Fatalf("Authorization = %q, want OAuth bearer token", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer resourceServer.Close()

	client, err := NewClient(Config{
		OAuth: OAuthConfig{
			ClientID:     "client-id",
			ClientSecret: "client-secret",
			TokenURL:     tokenServer.URL,
		},
		VerifySSL: proxyconfig.VerifySSL{
			Mode:         proxyconfig.VerifySSLCABundle,
			CABundlePath: writeCertificateBundle(t, tokenServer.Certificate()),
		},
	})
	if err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	resp, err := client.Get(resourceServer.URL)
	if err != nil {
		t.Fatalf("client.Get returned error: %v", err)
	}
	resp.Body.Close()
}

func TestNewClientIgnoresPartialOAuthConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Fatalf("Authorization = %q, want no OAuth header for partial config", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	client, err := NewClient(Config{OAuth: OAuthConfig{ClientID: "client-id"}})
	if err != nil {
		t.Fatalf("NewClient returned error: %v", err)
	}

	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatalf("client.Get returned error: %v", err)
	}
	resp.Body.Close()
}

func writeCertificateBundle(t *testing.T, cert *x509.Certificate) string {
	t.Helper()

	path := t.TempDir() + "/ca.pem"
	if err := os.WriteFile(path, []byte(certificateBundlePEM(cert)), 0o600); err != nil {
		t.Fatalf("write CA bundle: %v", err)
	}
	return path
}

func certificateBundlePEM(cert *x509.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}))
}
