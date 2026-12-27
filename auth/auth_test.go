package auth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBoundSigner(t *testing.T) {
	for _, url := range []string{"https://service/a", "https://service.bad", "http://service", "https://user@service"} {
		r, _ := http.NewRequest("GET", url, nil)
		err := Signer("https://service", StaticToken("key"))(r)
		if (err == nil) != (url == "https://service/a") {
			t.Fatal(url)
		}
	}
}

func TestRotation(t *testing.T) {
	var calls atomic.Int32
	c := Cache{Source: func(context.Context) (Token, error) {
		return Token{AccessToken: fmt.Sprint(calls.Add(1)), ExpiresAt: time.Now().Add(time.Hour)}, nil
	}}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.Token(context.Background())
			c.Reject("1")
			_, _ = c.Token(context.Background())
		}()
	}
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestIssuerAudience(t *testing.T) {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"active":true,"iss":"trusted","sub":"a","scope":"exec","exp":%d,"aud":["api"]}`, time.Now().Unix()+10)
	}))
	defer ts.Close()
	remote := Remote{Client: ts.Client(), Endpoint: ts.URL, ClientID: "client", Secret: "secret", Issuer: "trusted", Audience: "api"}
	r := httptest.NewRequest("GET", "https://service", nil)
	r.Header.Set("Authorization", "Bearer key")
	i, e := remote.Authenticate(context.Background(), r)
	if e != nil || !i.Allows("exec") {
		t.Fatal(i, e)
	}
	remote.Audience = "other"
	if _, e := remote.Authenticate(context.Background(), r); e == nil {
		t.Fatal("wrong audience")
	}
}

func BenchmarkCachedToken(b *testing.B) {
	c := Cache{Source: StaticToken("test")}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = c.Token(context.Background())
		}
	})
}
