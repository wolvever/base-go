package bceiam

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"net/http"
	"net/http/httptest"
	"testing"

	auth "github.com/wolvever/base-go/auth-go"
)

func TestAuthorityFailures(t *testing.T) {
	r := httptest.NewRequest("GET", "https://service", nil)
	r.Header.Set("Authorization", "Bearer example")
	for _, status := range []int{401, 403, 429, 503, 0} {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
		}))
		v := Verifier{Endpoint: s.URL, Console: auth.StaticToken("console"), Client: s.Client()}
		if status == 0 {
			s.Close()
		}
		_, err := v.Authenticate(context.Background(), r)
		s.Close()
		want := auth.ErrUnavailable
		if status == 401 || status == 403 {
			want = auth.ErrDenied
		}
		if !errors.Is(err, want) {
			t.Errorf("IAM status %d: %v, want %v", status, err, want)
		}
	}
}

func TestEndpoints(t *testing.T) {
	for _, version := range []string{"/v1", "/v2"} {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body map[string]map[string]string
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil || body["auth"]["bearerToken"] != "Bearer example" {
				t.Error("invalid IAM request")
			}
			if r.URL.Path != version+"/BCE-BEARER/authn" || r.Header.Get("X-Auth-Token") != "console" {
				t.Error("wrong route")
			}
			w.Header().Set("X-Subject-Token", "ok")
			fmt.Fprint(w, `{"token":{"user":{"id":"alice","domain":{"id":"tenant"}},"expires_at":"2099-01-01T00:00:00Z"}}`)
		}))
		defer s.Close()
		v := Verifier{Endpoint: s.URL + version, Console: auth.StaticToken("console"), Client: s.Client()}
		r := httptest.NewRequest("GET", "https://example.com", nil)
		r.Header.Set("Authorization", "Bearer example")
		if id, e := v.Authenticate(context.Background(), r); e != nil || id.Subject != "alice" || id.Tenant != "tenant" {
			t.Fatal(e)
		}
		v.Client = nil
		if _, e := v.Authenticate(context.Background(), r); e == nil {
			t.Fatal("untrusted tls")
		}
	}
}
