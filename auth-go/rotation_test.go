package auth

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCancelledRefresh(t *testing.T) {
	start := make(chan struct{})
	calls := 0
	c := Cache{Source: func(ctx context.Context) (Token, error) {
		calls++
		if calls == 1 {
			close(start)
			<-ctx.Done()
			return Token{}, ctx.Err()
		}
		return Token{AccessToken: "new"}, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, e := c.Token(ctx); done <- e }()
	<-start
	cancel()
	token, e := c.Token(context.Background())
	if e != nil || token.AccessToken != "new" || !errors.Is(<-done, context.Canceled) {
		t.Fatal("did not recover")
	}
}
func TestUnknownRotation(t *testing.T) {
	calls := 0
	c := Cache{Source: func(context.Context) (Token, error) { calls++; return Token{}, ErrRotationUnknown }}
	for i := 0; i < 3; i++ {
		if _, err := c.Token(context.Background()); err != ErrRotationUnknown {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal("retried one-time token")
	}
	c.Reset(StaticToken("new"))
	if token, err := c.Token(context.Background()); err != nil || token.AccessToken != "new" {
		t.Fatal("new login did not clear the failed refresh")
	}
}

func TestCacheUsesOriginalLifetime(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name string
		age  time.Duration
		want string
	}{
		{"before final third", time.Hour, "original"},
		{"in final third", 150 * time.Minute, "fresh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issued := now.Add(-tc.age)
			first := true
			c := Cache{Source: func(context.Context) (Token, error) {
				if first {
					first = false
					return Token{AccessToken: "original", IssuedAt: issued, ExpiresAt: issued.Add(3 * time.Hour)}, nil
				}
				return Token{AccessToken: "fresh"}, nil
			}}
			if _, err := c.Token(context.Background()); err != nil {
				t.Fatal(err)
			}
			if token, err := c.Token(context.Background()); err != nil || token.AccessToken != tc.want {
				t.Fatalf("unexpected refresh at age %s, error %v", tc.age, err)
			}
		})
	}
}

func TestResetDuringRefresh(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"late success", nil},
		{"late failure", ErrRotationUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, release := make(chan struct{}), make(chan struct{})
			c := Cache{Source: func(context.Context) (Token, error) {
				close(start)
				<-release
				return Token{AccessToken: "old"}, tc.err
			}}
			done := make(chan bool, 1)
			go func() {
				token, err := c.Token(context.Background())
				done <- token.AccessToken == "" && errors.Is(err, ErrDenied)
			}()
			<-start
			c.Reset(StaticToken("new"))
			close(release)
			if !<-done {
				t.Fatal("a request from a previous login must fail after reset")
			}
			if token, err := c.Token(context.Background()); err != nil || token.AccessToken != "new" {
				t.Fatal("stale refresh replaced the new login")
			}
			c.Reset(nil)
			if _, err := c.Token(context.Background()); !errors.Is(err, ErrDenied) {
				t.Fatal("logout did not invalidate the credential")
			}
		})
	}
}
