package basesdk_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	basesdk "github.com/wolvever/base-go/base-sdk-go"
)

func TestRequestsUseFinalURLAndPreserveAPIError(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "test" {
			t.Errorf("authorization = %q", got)
		}
		w.Header().Set("X-Request-Id", "rq-42")
		w.Header().Set("ETag", `"rev-2"`)
		w.WriteHeader(http.StatusPreconditionFailed)
		fmt.Fprint(w, `{"code":"PreconditionFailed","message":"changed","details":{"revision":"rev-2"}}`)
	}))
	defer api.Close()

	client, err := basesdk.NewClient(basesdk.Config{
		Endpoint: api.URL + "/service/%E6%B5%8B%E8%AF%95",
		Signer: func(r *http.Request) error {
			if r.URL.EscapedPath() != "/service/%E6%B5%8B%E8%AF%95/files/a%20b" || r.URL.RawQuery != "name=a%26b" {
				return fmt.Errorf("unexpected canonical target %q", r.URL.RequestURI())
			}
			r.Header.Set("Authorization", "test")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(context.Background(), basesdk.Request{
		Method: http.MethodGet, Path: "/files/a%20b", Query: url.Values{"name": {"a&b"}},
	}, nil)
	var failure *basesdk.APIError
	if !errors.As(err, &failure) {
		t.Fatalf("expected APIError, got %v", err)
	}
	if failure.StatusCode != http.StatusPreconditionFailed || failure.Code != "PreconditionFailed" ||
		failure.RequestID != "rq-42" || string(failure.Details) != `{"revision":"rev-2"}` ||
		response.ETag != `"rev-2"` {
		t.Fatalf("response %+v, failure %+v", response, failure)
	}
}

func TestSignedRequestStopsAtRedirectAndDownloadOmitsCredentials(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, name := range []string{"Authorization", "X-Signature-Date", "X-Space-Id"} {
			if r.Header.Get(name) != "" {
				t.Errorf("download contains API header %s", name)
			}
		}
		fmt.Fprint(w, "download data")
	}))
	defer destination.Close()

	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer api.Close()

	calls := 0
	client, err := basesdk.NewClient(basesdk.Config{
		Endpoint: api.URL, Signer: func(r *http.Request) error {
			calls++
			r.Header.Set("Authorization", "test")
			r.Header.Set("X-Signature-Date", "test")
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	meta, err := client.Do(context.Background(), basesdk.Request{
		Method: http.MethodGet, Path: "/redirect",
		Header: http.Header{"X-Space-Id": {"test"}},
	}, nil)
	if err == nil || meta.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("signed redirect got %+v, %v", meta, err)
	}
	var dst strings.Builder
	if err := client.Download(context.Background(), destination.URL, &dst); err != nil {
		t.Fatal(err)
	}
	if dst.String() != "download data" || calls != 1 {
		t.Fatalf("got %q and %d signing calls", dst.String(), calls)
	}
}
