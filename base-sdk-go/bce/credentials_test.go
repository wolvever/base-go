package bce

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBCECredentialRefreshAndKeyRotation(t *testing.T) {
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	var offset atomic.Int64
	now := func() time.Time { return start.Add(time.Duration(offset.Load())) }
	var calls atomic.Int32
	provider := func(context.Context) (Credentials, error) {
		if calls.Add(1) == 1 {
			return Credentials{AccessKeyID: "access", SecretAccessKey: "original-key", SessionToken: "session-1", ExpiresAt: start.Add(time.Hour)}, nil
		}
		return Credentials{AccessKeyID: "access", SecretAccessKey: "rotated-key"}, nil
	}
	signer, err := NewSigner(Config{CredentialProvider: provider, Region: "bj", Service: "miaoda", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, "https://example.test/items", nil)
	if err := signer(request); err != nil || request.Header.Get("X-Bce-Security-Token") != "session-1" {
		t.Fatalf("first sign: headers %v, error %v", request.Header, err)
	}
	offset.Store(int64(59*time.Minute + 30*time.Second))
	const concurrency = 24
	var wg sync.WaitGroup
	wg.Add(concurrency)
	for range concurrency {
		go func() {
			defer wg.Done()
			request := request.Clone(context.Background())
			if err := signer(request); err != nil || request.Header.Get("X-Bce-Security-Token") != "" {
				t.Errorf("rotated sign: headers %v, error %v", request.Header, err)
			}
		}()
	}
	wg.Wait()
	if calls.Load() != 2 {
		t.Fatalf("provider calls %d, want 2", calls.Load())
	}
	// The access key and day stay the same across the rotation.
	static, err := NewSigner(Config{
		AccessKeyID: "access", SecretAccessKey: "rotated-key", Region: "bj", Service: "miaoda", Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, elapsed := range []time.Duration{59*time.Minute + 30*time.Second, 13 * time.Hour} {
		offset.Store(int64(elapsed))
		want, got := request.Clone(context.Background()), request.Clone(context.Background())
		want.Header.Del("X-Bce-Security-Token")
		if err := static(want); err != nil {
			t.Fatal(err)
		}
		if err := signer(got); err != nil {
			t.Fatal(err)
		}
		if got.Header.Get("Authorization") != want.Header.Get("Authorization") ||
			!strings.Contains(got.Header.Get("Authorization"), "/"+now().Format("20060102")+"/") {
			t.Error("rotating signer used a stale derived key")
		}
	}
}

func TestCredentialProviderFailureRespectsExpiration(t *testing.T) {
	start := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	now := start
	providerError := errors.New("provider unavailable")
	calls := 0
	signer, err := NewSigner(Config{
		Now: func() time.Time { return now }, Region: "bj", Service: "miaoda",
		CredentialProvider: func(context.Context) (Credentials, error) {
			calls++
			if calls == 1 {
				return Credentials{AccessKeyID: "access", SecretAccessKey: "key", ExpiresAt: start.Add(time.Minute)}, nil
			}
			return Credentials{}, providerError
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, "https://example.test/items", nil)
	if err := signer(request); err != nil {
		t.Fatal(err)
	}
	now = start.Add(55 * time.Second)
	for range 2 {
		if err := signer(request); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 2 {
		t.Fatalf("provider ran %d times before expiration, want 2", calls)
	}
	now = start.Add(time.Minute)
	if err := signer(request); !errors.Is(err, providerError) || calls != 3 {
		t.Fatalf("expired credential was accepted: provider calls %d, error %v", calls, err)
	}
}

func TestCredentialRefreshCancellation(t *testing.T) {
	started := make(chan struct{})
	var calls atomic.Int32
	signer, err := NewSigner(Config{
		Region: "bj", Service: "miaoda",
		CredentialProvider: func(ctx context.Context) (Credentials, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-ctx.Done()
				return Credentials{}, ctx.Err()
			}
			return Credentials{AccessKeyID: "access", SecretAccessKey: "key"}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest(http.MethodGet, "https://example.test/items", nil)
	leaderCtx, stopLeader := context.WithCancel(context.Background())
	defer stopLeader()
	leaderDone := make(chan error, 1)
	go func() { leaderDone <- signer(request.Clone(leaderCtx)) }()
	<-started
	canceledCtx, stopWaiter := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stopWaiter()
	if err := signer(request.Clone(canceledCtx)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("canceled waiter error = %v", err)
	}
	waiterDone := make(chan error, 1)
	go func() { waiterDone <- signer(request.Clone(context.Background())) }()
	stopLeader()
	if err := <-leaderDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled leader error = %v", err)
	}
	if err := <-waiterDone; err != nil || calls.Load() != 2 {
		t.Fatalf("live waiter error = %v, provider calls %d", err, calls.Load())
	}
}
