package basesdk

import (
	"net/http"
	"testing"
)

func TestBearerSigner(t *testing.T) {
	if _, err := NewBearerSigner("invalid\r\ntoken"); err == nil {
		t.Fatal("accepted a bearer token containing a line break")
	}
	signer, err := NewBearerSigner("opaque-token")
	if err != nil {
		t.Fatal(err)
	}
	req := &http.Request{}
	if err := signer(req); err != nil {
		t.Fatal(err)
	}
	if got := req.Header.Get("Authorization"); got != "Bearer opaque-token" {
		t.Errorf("authorization = %q", got)
	}
}
