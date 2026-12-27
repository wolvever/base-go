package oauth

import (
	"context"
	"golang.org/x/oauth2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBrowserRotationAndRevoke(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/revoke" {
			if r.FormValue("token") != "new" {
				t.Error("wrong grant")
			}
			return
		}
		if r.FormValue("refresh_token") != "old" && r.FormValue("code_verifier") == "" {
			t.Error("missing proof")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"access_token":"access","refresh_token":"new","token_type":"Bearer","expires_in":900}`))
	}))
	defer s.Close()
	p := Provider{Client: s.Client(), RevocationURL: s.URL + "/revoke", Config: oauth2.Config{ClientID: "client", Endpoint: oauth2.Endpoint{AuthURL: s.URL, TokenURL: s.URL, AuthStyle: oauth2.AuthStyleInParams}}}
	ctx := context.Background()
	verifier := oauth2.GenerateVerifier()
	u, e := p.BrowserURL("state", verifier)
	if e != nil || !strings.Contains(u, "code_challenge_method=S256") {
		t.Fatal(e)
	}
	if _, e = p.Exchange(ctx, "code", verifier); e != nil {
		t.Fatal(e)
	}
	rotated, e := p.Refresh(ctx, "old")
	if e != nil || p.Revoke(ctx, rotated.RefreshToken) != nil {
		t.Fatal("rotation failed")
	}
}
