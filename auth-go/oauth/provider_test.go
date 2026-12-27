package oauth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscover(t *testing.T) {
	for _, issuer := range []string{"trusted", "other"} {
		s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			name := "https://" + r.Host
			if issuer == "other" {
				name = "https://other"
			}
			fmt.Fprintf(w, `{"issuer":%q,"authorization_endpoint":%q,"token_endpoint":%q,"device_authorization_endpoint":%q}`, name, name+"/auth", name+"/token", name+"/device")
		}))
		_, err := Discover(context.Background(), s.Client(), s.URL, "cli", nil)
		s.Close()
		if (err == nil) != (issuer == "trusted") {
			t.Fatal(issuer, err)
		}
	}
}
