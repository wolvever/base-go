package wsclient

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUpgradeClient(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" || r.Header.Get("X-Signed") != "yes" {
			t.Error("unexpected upgrade")
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer server.Close()
	base := server.Client()
	transport := base.Transport
	calls := 0
	c := NewUpgradeClient(base, func(r *http.Request) error {
		calls++
		r.Header.Set("X-Signed", "yes")
		return nil
	})
	req, _ := http.NewRequest("GET", server.URL, nil)
	for i := 0; i < 2; i++ {
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 302 {
			t.Fatal(res.StatusCode)
		}
	}
	if calls != 2 || base.Transport != transport || base.CheckRedirect != nil || req.Header.Get("X-Signed") != "" {
		t.Fatal("shared client or request was changed, or signer skipped")
	}
	denied := errors.New("denied")
	c = NewUpgradeClient(nil, func(*http.Request) error { return denied })
	if _, err := c.Do(req); !errors.Is(err, denied) {
		t.Fatal(err)
	}
}

func TestUpgradeDoesNotInheritDefaultClient(t *testing.T) {
	old := http.DefaultClient
	http.DefaultClient = &http.Client{Timeout: 1}
	defer func() { http.DefaultClient = old }()
	if NewUpgradeClient(nil, nil).Timeout != 0 {
		t.Fatal("inherited global client defaults")
	}
}
