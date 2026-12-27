// Package sdk provides pagination and an HTTP client for OpenAPI services.
package sdk

import (
	"context"
	"errors"
	"math"
	"net"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

// DefaultRequestIDHeader selects the request ID in the HTTP response.
const DefaultRequestIDHeader = "X-Request-Id"

// ErrBodyLimit reports that a successful response exceeded Config.MaxBody.
var ErrBodyLimit = errors.New("response exceeds size limit")

// Signer authenticates the final HTTP request. For streaming bodies, a signer
// that hashes the payload must restore the body before returning.
type Signer func(*http.Request) error

// Config configures a transport. Endpoint may include a deployment base path.
type Config struct {
	Endpoint           string
	HTTPClient         *http.Client
	DownloadHTTPClient *http.Client
	Signer             Signer
	RetryPolicy        *RetryPolicy

	// RequestIDHeader selects the response header. Defaults to X-Request-Id.
	RequestIDHeader string
	UserAgent       string
	// Nonzero timeouts customize the default HTTP transport.
	DialTimeout   time.Duration
	HeaderTimeout time.Duration
	// MaxBody bounds successful Do responses in bytes. Zero leaves them unlimited.
	MaxBody int64
	// OnAttempt receives response metadata and must be safe for concurrent use.
	OnAttempt func(context.Context, Attempt)
}

// Attempt describes one HTTP exchange up to receipt of the response headers.
type Attempt struct {
	Number     int
	Method     string
	StatusCode int
	Duration   time.Duration
}

// Stats counts API attempts. Failures include transport errors and status codes >= 400.
type Stats struct {
	Attempts, Retries, Failures uint64
}

// Client sends OpenAPI requests. Reuse it across calls and goroutines.
type Client struct {
	endpoint                    *url.URL
	api                         http.Client
	download                    *http.Client
	timeout                     time.Duration
	signer                      Signer
	retry                       RetryPolicy
	requestIDHeader             string
	userAgent                   string
	maxBody                     int64
	onAttempt                   func(context.Context, Attempt)
	attempts, retries, failures atomic.Uint64
}

// NewClient validates the configuration and creates an HTTP client.
func NewClient(cfg Config) (*Client, error) {
	endpoint, err := url.Parse(cfg.Endpoint)
	if err != nil || !validURL(endpoint) || endpoint.RawQuery != "" || endpoint.ForceQuery {
		return nil, errors.New("endpoint must be an HTTP(S) URL without credentials, query, or fragment")
	}
	retry, err := retryPolicy(cfg.RetryPolicy)
	if err != nil {
		return nil, err
	}
	if cfg.RequestIDHeader == "" {
		cfg.RequestIDHeader = DefaultRequestIDHeader
	}
	if !validHeader(cfg.RequestIDHeader) {
		return nil, errors.New("invalid request ID header name")
	}
	if cfg.MaxBody < 0 || cfg.MaxBody == math.MaxInt64 || cfg.DialTimeout < 0 || cfg.HeaderTimeout < 0 {
		return nil, errors.New("invalid body limit or timeout")
	}
	// Keep the original overall budget for Do without cutting off Open streams.
	timeout := time.Minute
	var api http.Client
	if cfg.HTTPClient != nil {
		api = *cfg.HTTPClient
		timeout = api.Timeout
	}
	if cfg.DialTimeout > 0 || cfg.HeaderTimeout > 0 {
		if api.Transport != nil {
			return nil, errors.New("set timeouts on the custom transport or use the default transport")
		}
		tr, ok := http.DefaultTransport.(*http.Transport)
		if !ok {
			return nil, errors.New("custom default transport requires its own timeout settings")
		}
		transport := tr.Clone()
		if cfg.DialTimeout > 0 {
			transport.DialContext = (&net.Dialer{Timeout: cfg.DialTimeout, KeepAlive: 30 * time.Second}).DialContext
			transport.TLSHandshakeTimeout = cfg.DialTimeout
		}
		if cfg.HeaderTimeout > 0 {
			transport.ResponseHeaderTimeout = cfg.HeaderTimeout
		}
		api.Transport = transport
	}
	// A redirect could change the signed path or send API credentials elsewhere.
	api.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	downloader := cfg.DownloadHTTPClient
	if downloader == nil {
		downloader = &http.Client{Timeout: 60 * time.Second}
	}
	return &Client{
		endpoint:        endpoint,
		api:             api,
		download:        downloader,
		signer:          cfg.Signer,
		retry:           retry,
		requestIDHeader: http.CanonicalHeaderKey(cfg.RequestIDHeader),
		userAgent:       cfg.UserAgent,
		maxBody:         cfg.MaxBody,
		onAttempt:       cfg.OnAttempt,
		timeout:         timeout,
	}, nil
}

func validHeader(name string) bool {
	// HTTP methods and header names use the same token grammar.
	_, err := http.NewRequest(name, "/", nil)
	return name != "" && err == nil
}

// Stats returns the cumulative attempt, retry and failure counts.
func (c *Client) Stats() Stats {
	return Stats{Attempts: c.attempts.Load(), Retries: c.retries.Load(), Failures: c.failures.Load()}
}

func validURL(u *url.URL) bool {
	return u != nil && (u.Scheme == "http" || u.Scheme == "https") &&
		u.Host != "" && u.User == nil && u.Fragment == "" && u.Opaque == ""
}

// Do decodes one JSON response. Its timeout covers signing, all attempts,
// backoff, and reading the body. Use Open for long-lived streams.
func (c *Client) Do(ctx context.Context, input Request, out any) (Response, error) {
	if ctx == nil {
		return Response{}, errors.New("request context is required")
	}
	if c.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.timeout)
		defer cancel()
	}
	res, err := c.open(ctx, input)
	meta := c.metadata(res)
	if err != nil {
		return meta, err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return meta, httpError(res, meta)
	}
	return meta, decodeResponse(res, out, c.maxBody)
}

// Open returns the final HTTP response, including non-2xx responses. The
// caller checks the status and closes Body. The caller's context and any
// injected http.Client timeout remain in force until the body is closed.
func (c *Client) Open(ctx context.Context, input Request) (*http.Response, error) {
	res, err := c.open(ctx, input)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (c *Client) send(req *http.Request, attempt int) (*http.Response, error) {
	c.attempts.Add(1)
	if attempt > 1 {
		c.retries.Add(1)
	}
	var start time.Time
	if c.onAttempt != nil {
		start = time.Now()
	}
	res, err := c.api.Do(req)
	status := 0
	if res != nil {
		status = res.StatusCode
	}
	if err != nil || status >= 400 {
		c.failures.Add(1)
	}
	if c.onAttempt != nil {
		c.onAttempt(req.Context(), Attempt{Number: attempt, Method: req.Method, StatusCode: status, Duration: time.Since(start)})
	}
	return res, err
}
