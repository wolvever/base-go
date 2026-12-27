package basesdk

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestIDHeader(t *testing.T) {
	for _, tc := range []struct{ name, field, expected string }{
		{"default", "", "normal"},
		{"custom", "x-trace-id", "custom"},
		{"unrelated", "X-Unset", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewClient(Config{Endpoint: "https://service.example", RequestIDHeader: tc.field,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if len(r.Header.Values("X-Request-Id")) != 0 {
						t.Error("unexpected automatic request ID")
					}
					return &http.Response{StatusCode: 400, Header: http.Header{
						"X-Request-Id": {"normal"}, "X-Trace-Id": {"custom"}, "X-Provider-Request-Id": {"other"},
					}, Body: http.NoBody}, nil
				})}})
			if err != nil {
				t.Fatal(err)
			}
			meta, err := client.Do(context.Background(), Request{Method: "GET", Path: "/test"}, nil)
			var e *APIError
			if !errors.As(err, &e) || meta.RequestID != tc.expected || e.RequestID != tc.expected {
				t.Fatalf("got %+v, %v", meta, err)
			}
		})
	}
	if _, err := NewClient(Config{Endpoint: "https://example.test", RequestIDHeader: "X-Invalid\r\nHeader"}); err == nil {
		t.Fatal("accepted invalid header")
	}
}

func TestExplicitRequestIDIsStableAndSigned(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		signed, sent, observed := 0, 0, 0
		expected := ""
		header := make(http.Header)
		if explicit {
			expected = "provided"
			header["x-correlation-id"] = []string{expected}
		}
		c, err := NewClient(Config{Endpoint: "https://example.test", RequestIDHeader: "X-Correlation-ID",
			OnAttempt: func(ctx context.Context, a Attempt) {
				observed++
				if a.Number != observed || a.StatusCode == 0 || a.Method != "GET" {
					t.Errorf("attempt %+v", a)
				}
			},
			Signer: func(r *http.Request) error {
				signed++
				if got := r.Header.Get("X-Correlation-ID"); got != expected || len(r.Header.Values("X-Correlation-ID")) > 1 {
					return fmt.Errorf("got ID %q", got)
				}
				return nil
			},
			HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				sent++
				status := 200
				if sent == 1 {
					status = 503
				}
				h := make(http.Header)
				h.Set("X-Correlation-ID", fmt.Sprintf("reply-%d", sent))
				return &http.Response{StatusCode: status, Header: h, Body: http.NoBody}, nil
			})}})
		if err != nil {
			t.Fatal(err)
		}
		meta, err := c.Do(context.Background(), Request{Method: "GET", Path: "/test", Header: header, RetryPolicy: &RetryPolicy{BaseDelay: time.Nanosecond}}, nil)
		if err != nil || signed != 2 || meta.RequestID != "reply-2" || observed != 2 {
			t.Fatalf("observed=%d signed=%d meta=%+v err=%v", observed, signed, meta, err)
		}
		if got := c.Stats(); got != (Stats{Attempts: 2, Retries: 1, Failures: 1}) {
			t.Fatalf("stats=%+v", got)
		}
	}
}

func TestOpenPreservesStreamingAcceptAndLifetime(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "application/x-ndjson" {
			t.Error("Accept was overridden")
		}
		fmt.Fprintln(w, 1)
		w.(http.Flusher).Flush()
		select {
		case <-release:
			fmt.Fprintln(w, 2)
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := NewClient(Config{Endpoint: srv.URL, MaxBody: 1})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Open(ctx, Request{Method: "GET", Path: "/events", Header: http.Header{"Accept": {"application/x-ndjson"}}})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	close(release)
	body, err := io.ReadAll(res.Body)
	if err != nil || string(body) != "1\n2\n" {
		t.Fatalf("stream %q %v", body, err)
	}
}

func TestPerRequestRetryAndBodyLimit(t *testing.T) {
	calls := 0
	c, err := NewClient(Config{Endpoint: "https://example.test", MaxBody: 3, HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		status := 503
		if calls > 1 {
			status = 200
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("true"))}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	var result bool
	req := Request{Method: "GET", Path: "/test", RetryPolicy: &RetryPolicy{ShouldRetry: func(status int, h http.Header, err error) bool {
		return status == 503 && h.Get("Retry-After") != ""
	}}}
	meta, err := c.Do(context.Background(), req, &result)
	if err == nil || meta.StatusCode != 503 || calls != 1 {
		t.Fatalf("unexpected retry: %+v, %v", meta, err)
	}
	_, err = c.Do(context.Background(), req, &result)
	if !errors.Is(err, ErrBodyLimit) || result {
		t.Fatalf("limit %v, decoded %v", err, result)
	}
}

func TestNoRequestIDFallbackToProviderHeader(t *testing.T) {
	c, err := NewClient(Config{
		Endpoint: "https://example.test",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusNoContent, Header: http.Header{"X-Provider-Request-Id": {"provider"}}, Body: http.NoBody}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := c.Do(context.Background(), Request{Method: "GET", Path: "/info"}, nil)
	if err != nil || meta.RequestID != "" || meta.Header.Get("X-Provider-Request-Id") != "provider" {
		t.Fatalf("metadata %+v, err=%v", meta, err)
	}
}

func TestDefaultBodyLimitAndDownloadClient(t *testing.T) {
	const size = 17 << 20
	downloads := 0
	c, err := NewClient(Config{
		Endpoint: "https://service.example",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, ContentLength: size, Body: io.NopCloser(io.LimitReader(zeros{}, size))}, nil
		})},
		DownloadHTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			downloads++
			if r.URL.Host != "files.example" || r.Header.Get("Authorization") != "" {
				t.Errorf("unexpected download request")
			}
			return &http.Response{StatusCode: 403, Header: http.Header{"X-Trace-Id": {"file-id"}}, Body: http.NoBody}, nil
		})},
		RequestIDHeader: "X-Trace-Id",
		Signer:          func(r *http.Request) error { r.Header.Set("Authorization", "test"); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Do(context.Background(), Request{Method: "GET", Path: "/large"}, nil); err != nil {
		t.Fatal(err)
	}
	err = c.Download(context.Background(), "https://files.example/asset", io.Discard)
	var failure *APIError
	if !errors.As(err, &failure) || failure.RequestID != "file-id" || downloads != 1 {
		t.Fatalf("download err=%v calls=%d", err, downloads)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }
