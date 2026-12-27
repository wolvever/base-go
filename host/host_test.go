package host

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/wolvever/base-go/middleware"
)

func TestRequestID(t *testing.T) {
	r := NewGinEngine()
	r.GET("/ping", middleware.Ping())
	for _, path := range []string{"/ping", "/missing"} {
		for _, incoming := range []string{"", "caller-42"} {
			req := httptest.NewRequest("GET", path, nil)
			if incoming != "" {
				req.Header.Set("X-Request-ID", incoming)
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			id := w.Header().Get("X-Request-ID")
			if id == "" || id != req.Header.Get("X-Request-ID") || incoming != "" && incoming != id {
				t.Fatalf("incoming %q, returned %q", incoming, id)
			}
			if path == "/ping" {
				if w.Code != 200 || w.Body.String() != "pong" {
					t.Fatal(w.Code, w.Body.String())
				}
				continue
			}
			var body struct {
				RequestID string `json:"requestId"`
			}
			if w.Code != 404 || json.Unmarshal(w.Body.Bytes(), &body) != nil || body.RequestID != id {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
}
