package httpclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jeeftor/go-mcp-proxy/internal/proxyconfig"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

const (
	defaultTimeout = 30 * time.Second

	// RedactedHeaderValue is used when logging sensitive outbound headers.
	RedactedHeaderValue = "***MASKED***"
)

type Config struct {
	Headers     map[string]string
	AccessToken string
	OAuth       OAuthConfig
	Timeout     time.Duration
	VerifySSL   proxyconfig.VerifySSL
}

type OAuthConfig struct {
	ClientID     string
	ClientSecret string
	TokenURL     string
}

func (c OAuthConfig) IsZero() bool {
	return c.ClientID == "" && c.ClientSecret == "" && c.TokenURL == ""
}

func (c OAuthConfig) Complete() bool {
	return c.ClientID != "" && c.ClientSecret != "" && c.TokenURL != ""
}

func NewClient(config Config) (*http.Client, error) {
	transport, err := newTransport(config.VerifySSL)
	if err != nil {
		return nil, err
	}

	if config.OAuth.Complete() {
		tokenContext := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: transport})
		oauthConfig := &clientcredentials.Config{
			ClientID:     config.OAuth.ClientID,
			ClientSecret: config.OAuth.ClientSecret,
			TokenURL:     config.OAuth.TokenURL,
		}
		transport = &oauth2.Transport{
			Source: oauthConfig.TokenSource(tokenContext),
			Base:   transport,
		}
	}

	headers := HeadersWithBearerToken(config.Headers, config.AccessToken)
	if len(headers) > 0 {
		transport = headerRoundTripper{
			headers: headers,
			next:    transport,
		}
	}

	timeout := config.Timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}

	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
	}, nil
}

func HeadersWithBearerToken(headers map[string]string, token string) map[string]string {
	out := copyHeaders(headers)
	if token != "" {
		out["Authorization"] = "Bearer " + token
	}
	return out
}

func RedactSensitiveHeaders(headers map[string]string) map[string]string {
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		if isSensitiveHeader(key) {
			out[key] = RedactedHeaderValue
			continue
		}
		out[key] = value
	}
	return out
}

type headerRoundTripper struct {
	headers map[string]string
	next    http.RoundTripper
}

func (t headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	next := t.next
	if next == nil {
		next = http.DefaultTransport
	}

	cloned := req.Clone(req.Context())
	cloned.Header = req.Header.Clone()
	for key, value := range t.headers {
		cloned.Header.Set(key, value)
	}
	return next.RoundTrip(cloned)
}

func newTransport(verifySSL proxyconfig.VerifySSL) (http.RoundTripper, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()

	switch verifySSL.Mode {
	case "", proxyconfig.VerifySSLDefault, proxyconfig.VerifySSLEnabled:
		return transport, nil
	case proxyconfig.VerifySSLDisabled:
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
		return transport, nil
	case proxyconfig.VerifySSLCABundle:
		roots, err := loadCABundle(verifySSL.CABundlePath)
		if err != nil {
			return nil, err
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: roots}
		return transport, nil
	case proxyconfig.VerifySSLCABundlePEM:
		roots, err := certPoolWithPEM([]byte(verifySSL.CABundlePEM), "GO_MCP_PROXY_CA_BUNDLE_PEM")
		if err != nil {
			return nil, err
		}
		transport.TLSClientConfig = &tls.Config{RootCAs: roots}
		return transport, nil
	default:
		return nil, fmt.Errorf("unsupported verify SSL mode %q", verifySSL.Mode)
	}
}

func loadCABundle(path string) (*x509.CertPool, error) {
	pemBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read CA bundle %q: %w", path, err)
	}
	return certPoolWithPEM(pemBytes, fmt.Sprintf("CA bundle %q", path))
}

func certPoolWithPEM(pemBytes []byte, label string) (*x509.CertPool, error) {
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if !roots.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("%s does not contain any PEM certificates", label)
	}
	return roots, nil
}

func copyHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		out[key] = value
	}
	return out
}

func isSensitiveHeader(key string) bool {
	switch strings.ToLower(key) {
	case "authorization", "x-api-key", "cookie", "cf-access-client-secret":
		return true
	default:
		return false
	}
}
