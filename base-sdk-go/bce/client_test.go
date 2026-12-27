package bce_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	basesdk "github.com/wolvever/base-go/base-sdk-go"
	"github.com/wolvever/base-go/base-sdk-go/bce"
)

func TestClientOptIn(t *testing.T) {
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/signed" {
			if !strings.HasPrefix(r.Header.Get("Authorization"), "bce-auth-v2/") || r.Header.Get("X-Bce-Date") == "" {
				t.Error("missing BCE signature")
			}
		} else if r.Header.Get("Authorization") != "" || r.Header.Get("X-Bce-Date") != "" {
			t.Error("unexpected credentials on default request")
		}
		w.Header().Set("X-Request-ID", "default")
		w.Header().Set("X-Bce-Request-Id", "cloud")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer api.Close()
	signer, err := bce.NewSigner(bce.Config{AccessKeyID: "test-access", SecretAccessKey: "test-secret", Region: "bj", Service: "bos"})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/plain", "/signed", "/plain"} {
		cfg := basesdk.Config{Endpoint: api.URL, HTTPClient: api.Client()}
		want := "default"
		if path == "/signed" {
			cfg.Signer = signer
			cfg.RequestIDHeader = "X-Bce-Request-Id"
			want = "cloud"
		}
		client, err := basesdk.NewClient(cfg)
		if err != nil {
			t.Fatal(err)
		}
		meta, err := client.Do(context.Background(), basesdk.Request{Method: "GET", Path: path}, nil)
		if err != nil || meta.RequestID != want {
			t.Fatalf("%s: request ID %q, want %q, error %v", path, meta.RequestID, want, err)
		}
	}
}
