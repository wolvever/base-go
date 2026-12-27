package basesdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRetryRebuildsJSONAndReturnsFinalError(t *testing.T) {
	var sent atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := sent.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != `{"name":"test"}` || r.ContentLength != int64(len(body)) {
			t.Errorf("body %q, length %d, error %v", body, r.ContentLength, err)
		}
		if r.URL.Query().Get("clientToken") != "same-token" ||
			r.Header.Get("X-Test-Signature") != fmt.Sprint(attempt) || r.Header.Get("If-Match") != `"rev-1"` {
			t.Errorf("attempt %d: query %s, headers %v", attempt, r.URL.RawQuery, r.Header)
		}
		w.Header().Set("X-Request-Id", fmt.Sprintf("request-%d", attempt))
		switch attempt {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.Header().Set("ETag", `"rev-2"`)
			w.WriteHeader(http.StatusPreconditionFailed)
			fmt.Fprint(w, `{"code":"Changed","message":"revision changed","details":{"revision":2}}`)
		}
	}))
	defer server.Close()
	signed := 0
	client, err := NewClient(Config{
		Endpoint: server.URL, RetryPolicy: &RetryPolicy{BaseDelay: time.Nanosecond},
		Signer: func(r *http.Request) error {
			if r.Header.Get("X-Test-Signature") != "" {
				t.Error("new attempt retained the old signature")
			}
			signed++
			r.Header.Set("X-Test-Signature", fmt.Sprint(signed))
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, err := JSONBody(map[string]string{"name": "test"})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := client.Do(context.Background(), Request{
		Method: http.MethodPost, Path: "/things", Body: body, Retryable: true,
		Query: url.Values{"clientToken": {"same-token"}}, Header: http.Header{"If-Match": {`"rev-1"`}},
	}, nil)
	var failure *APIError
	if signed != 3 || sent.Load() != 3 || meta.ETag != `"rev-2"` || !errors.As(err, &failure) ||
		failure.RequestID != "request-3" || failure.StatusCode != http.StatusPreconditionFailed ||
		failure.Code != "Changed" || string(failure.Details) != `{"revision":2}` {
		t.Fatalf("signed %d, sent %d, metadata %+v, error %v", signed, sent.Load(), meta, err)
	}
}

func TestRetryEligibility(t *testing.T) {
	for _, test := range []struct {
		name, method string
		replayable   bool
		oneShot      bool
		maxAttempts  int
		status       int
		want         int
	}{
		{name: "read", method: http.MethodGet, maxAttempts: 100, status: 503, want: 3},
		{name: "disabled", method: http.MethodGet, maxAttempts: 1, status: 503, want: 1},
		{name: "permanent HTTP error", method: http.MethodGet, status: 403, want: 1},
		{name: "unsafe method", method: http.MethodPut, status: 503, want: 1},
		{name: "explicit operation", method: http.MethodPost, status: 503, replayable: true, want: 3},
		{name: "streamed read", method: http.MethodGet, status: 503, oneShot: true, want: 1},
		{name: "streamed write", method: http.MethodPost, status: 503, replayable: true, oneShot: true, want: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			calls := 0
			client, err := NewClient(Config{
				Endpoint:    "https://example.test",
				RetryPolicy: &RetryPolicy{MaxAttempts: test.maxAttempts, BaseDelay: time.Nanosecond},
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.Body != nil {
						r.Body.Close()
					}
					return &http.Response{StatusCode: test.status, Body: http.NoBody}, nil
				})},
			})
			if err != nil {
				t.Fatal(err)
			}
			request := Request{Method: test.method, Path: "/things", Retryable: test.replayable,
				Query: url.Values{"clientToken": {"arbitrary"}}, Header: http.Header{"Idempotency-Key": {"arbitrary"}}}
			if test.oneShot {
				request.Body = io.NopCloser(strings.NewReader("stream"))
			}
			_, err = client.Do(context.Background(), request, nil)
			var failure *APIError
			if calls != test.want || !errors.As(err, &failure) || failure.StatusCode != test.status {
				t.Fatalf("sent %d requests, want %d, error %v", calls, test.want, err)
			}
		})
	}
}

func TestTransportRetryAndSignerFailure(t *testing.T) {
	for _, test := range []struct {
		name       string
		signErr    error
		wantSigned int
		wantSent   int
	}{
		{name: "transient transport", wantSigned: 2, wantSent: 2},
		{name: "signer failure", signErr: io.ErrUnexpectedEOF, wantSigned: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			signed, sent := 0, 0
			client, err := NewClient(Config{
				Endpoint: "https://example.test", RetryPolicy: &RetryPolicy{BaseDelay: time.Nanosecond},
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					sent++
					if sent == 1 {
						return nil, io.ErrUnexpectedEOF
					}
					return &http.Response{StatusCode: 204, Body: http.NoBody}, nil
				})},
				Signer: func(r *http.Request) error {
					signed++
					return test.signErr
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Do(context.Background(), Request{Method: http.MethodGet, Path: "/things"}, nil)
			if !errors.Is(err, test.signErr) || signed != test.wantSigned || sent != test.wantSent {
				t.Fatalf("signed %d, sent %d, error %v", signed, sent, err)
			}
		})
	}
}

func TestRetryAfterAndDeadline(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for header, want := range map[string]time.Duration{
		" 10 ": 10 * time.Second, now.Add(3 * time.Second).Format(http.TimeFormat): 3 * time.Second,
		now.Add(-time.Second).Format(http.TimeFormat): 0, "invalid": 0,
	} {
		if delay := retryAfterDelay(header, now); delay != want {
			t.Errorf("Retry-After %q: got %v, want %v", header, delay, want)
		}
	}
	calls := 0
	client, err := NewClient(Config{
		Endpoint: "https://example.test", RetryPolicy: &RetryPolicy{BaseDelay: time.Nanosecond},
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{
				StatusCode: 429, Header: http.Header{"Retry-After": {"1"}}, Body: http.NoBody,
			}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	meta, err := client.Do(ctx, Request{Method: http.MethodGet, Path: "/things"}, nil)
	if !errors.Is(err, context.DeadlineExceeded) || meta.StatusCode != 429 || calls != 1 {
		t.Fatalf("sent %d, metadata %+v, error %v", calls, meta, err)
	}
}

func TestRetryAfterBeyondPolicyReturnsResponse(t *testing.T) {
	for _, value := range []string{"3", "18446744073709551616000", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)} {
		t.Run(value, func(t *testing.T) {
			calls := 0
			client, err := NewClient(Config{
				Endpoint: "https://example.test",
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					return &http.Response{
						StatusCode: 429, Header: http.Header{"Retry-After": {value}},
						Body: io.NopCloser(strings.NewReader(`{"code":"Throttled"}`)),
					}, nil
				})},
			})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			meta, err := client.Do(ctx, Request{Method: http.MethodGet, Path: "/things"}, nil)
			var failure *APIError
			if calls != 1 || meta.StatusCode != 429 || !errors.As(err, &failure) || failure.Code != "Throttled" {
				t.Fatalf("sent %d, metadata %+v, error %v", calls, meta, err)
			}
		})
	}
}

func TestRetryBudgetIncludesBackoff(t *testing.T) {
	var calls atomic.Int32
	client, err := NewClient(Config{
		Endpoint: "https://example.test",
		HTTPClient: &http.Client{Timeout: 100 * time.Millisecond, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"1"}}, Body: http.NoBody}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Do(context.Background(), Request{Method: "GET", Path: "/test"}, nil)
	if !errors.Is(err, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatalf("attempts %d error %v", calls.Load(), err)
	}
}
