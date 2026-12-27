package basesdk

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func BenchmarkJSONRequest(b *testing.B) {
	for _, attemptCount := range []int{1, 2} {
		name := "first-attempt"
		if attemptCount > 1 {
			name = "with-retry"
		}
		b.Run(name, func(b *testing.B) {
			sent := 0
			client, err := NewClient(Config{
				Endpoint: "https://example.test", RetryPolicy: &RetryPolicy{BaseDelay: time.Nanosecond},
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					_, _ = io.Copy(io.Discard, r.Body)
					r.Body.Close()
					sent++
					if sent%attemptCount != 0 {
						return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"name":"result"}`))}, nil
				})},
			})
			if err != nil {
				b.Fatal(err)
			}
			input := Request{
				Method: http.MethodPost, Path: "/things", Retryable: true,
				Query: url.Values{"clientToken": {"benchmark"}},
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				input.Body, err = JSONBody(struct{ Name string }{Name: "input"})
				if err != nil {
					b.Fatal(err)
				}
				var output struct{ Name string }
				if _, err := client.Do(context.Background(), input, &output); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
