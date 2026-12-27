package basesdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// BodyFactory opens a new copy of the same request body for each attempt.
// The client closes each copy. A factory must return a non-nil body on success.
type BodyFactory func(context.Context) (io.ReadCloser, error)

// Request describes one OpenAPI operation.
type Request struct {
	Method string
	// Path is an escaped route rooted at the configured endpoint.
	Path   string
	Query  url.Values
	Header http.Header
	Body   io.Reader
	// BodyFactory is an alternative to Body for streams that can be reopened.
	BodyFactory BodyFactory
	// Retryable declares that the operation is safe to repeat. For writes,
	// the caller is responsible for idempotency, including any required token.
	Retryable bool
	// RetryPolicy overrides the client policy for this operation.
	RetryPolicy *RetryPolicy
	// ContentLength sets the known size of a non-empty stream.
	ContentLength int64
}

// JSONBody encodes a JSON request before the signer sees the request.
func JSONBody(v any) (io.Reader, error) {
	body, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode JSON request: %w", err)
	}
	return bytes.NewReader(body), nil
}

// On cancellation during backoff, the previous body is closed but Do can
// still return its status and request ID.
func (c *Client) open(ctx context.Context, input Request) (*http.Response, error) {
	if input.Body != nil && input.BodyFactory != nil {
		return nil, errors.New("specify either a request body or a body factory")
	}
	if ctx == nil {
		return nil, errors.New("request context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	route, err := url.Parse(input.Path)
	if err != nil || route.Scheme != "" || route.Host != "" ||
		route.User != nil || route.RawQuery != "" || route.ForceQuery ||
		route.Fragment != "" || !strings.HasPrefix(route.Path, "/") ||
		strings.HasPrefix(route.Path, "//") {
		return nil, errors.New("request path must be rooted and have no host, query, or fragment")
	}
	for _, segment := range strings.Split(route.Path, "/") {
		if segment == "." || segment == ".." {
			return nil, errors.New("request path must not contain dot segments")
		}
	}

	u := *c.endpoint
	u.Path = strings.TrimSuffix(c.endpoint.Path, "/") + route.Path
	u.RawPath = strings.TrimSuffix(c.endpoint.EscapedPath(), "/") + route.EscapedPath()
	u.RawQuery = input.Query.Encode()
	target := u.String()

	policy := c.retry
	if input.RetryPolicy != nil {
		policy, err = retryPolicy(input.RetryPolicy)
		if err != nil {
			return nil, err
		}
	}
	var getBody func() (io.ReadCloser, error)
	var contentLength int64
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		body := input.Body
		var opened io.ReadCloser
		var err error
		switch {
		case input.BodyFactory != nil:
			opened, err = input.BodyFactory(ctx)
		case attempt > 1 && getBody != nil:
			opened, err = getBody()
		}
		if err != nil {
			if opened != nil {
				opened.Close()
			}
			return nil, fmt.Errorf("open request body: %w", err)
		}
		if opened != nil {
			body = opened
		} else if input.BodyFactory != nil {
			return nil, errors.New("body factory returned a nil body")
		}
		req, err := http.NewRequestWithContext(ctx, input.Method, target, body)
		if err != nil {
			if opened != nil {
				opened.Close()
			}
			return nil, fmt.Errorf("construct request: %w", err)
		}
		if attempt == 1 {
			getBody, contentLength = req.GetBody, req.ContentLength
		} else if getBody != nil {
			req.GetBody, req.ContentLength = getBody, contentLength
		}
		canRetry := attempt < policy.MaxAttempts && (input.Retryable || safeMethod(req.Method)) &&
			(input.BodyFactory != nil || input.Body == nil || getBody != nil)
		for key, values := range input.Header {
			for _, value := range values {
				req.Header.Add(key, value)
			}
		}
		if input.ContentLength > 0 {
			req.ContentLength = input.ContentLength
		}
		if req.Header.Get("Accept") == "" {
			req.Header.Set("Accept", "application/json")
		}
		if c.userAgent != "" && req.Header.Get("User-Agent") == "" {
			req.Header.Set("User-Agent", c.userAgent)
		}
		if c.signer != nil {
			if err := c.signer(req); err != nil {
				if req.Body != nil {
					req.Body.Close()
				}
				return nil, fmt.Errorf("authenticate request: %w", err)
			}
		}
		// Rebuild and sign any body the SDK sends again.
		req.GetBody = nil
		res, err := c.send(req, attempt)
		if err != nil {
			if ctx.Err() != nil || !canRetry || !policy.retry(0, nil, err) {
				return nil, err
			}
			if err := waitRetry(ctx, policy.delay(attempt)); err != nil {
				return nil, err
			}
			continue
		}
		if !canRetry || !policy.retry(res.StatusCode, res.Header, nil) {
			return res, nil
		}
		if err := ctx.Err(); err != nil {
			res.Body.Close()
			return res, err
		}
		retryAfter := retryAfterDelay(res.Header.Get("Retry-After"), time.Now())
		if retryAfter > policy.MaxDelay {
			return res, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, errorBodyLimit))
		res.Body.Close()
		if err := waitRetry(ctx, max(policy.delay(attempt), retryAfter)); err != nil {
			return res, err
		}
	}
}
