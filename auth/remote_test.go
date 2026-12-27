package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDenyInvalidGrant(t *testing.T) {
	for _, claim := range []string{`"token_type":"refresh_token"`, `"token_use":"refresh"`, `"nbf":4102444799`} {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"active":true,"iss":"trusted","sub":"a","exp":4102444800,"aud":"api",%s}`, claim)
		}))
		remote := Remote{Client: ts.Client(), Endpoint: ts.URL, ClientID: "client", Secret: "secret", Issuer: "trusted", Audience: "api"}
		r := httptest.NewRequest("GET", "https://service", nil)
		r.Header.Set("Authorization", "Bearer key")
		if _, e := remote.Authenticate(context.Background(), r); e == nil {
			t.Fatal(claim)
		}
		ts.Close()
	}
}
