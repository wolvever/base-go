package idempotence

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestStoreReplayAndExpiry(t *testing.T) {
	store := NewStore(time.Minute)
	ctx := context.Background()
	key := Key{Scope: "caller", Token: "token"}
	fingerprint := Fingerprint("POST", "/resource", []byte(`{"name":"test"}`))
	calls := 0
	work := func() (Response, error) {
		calls++
		return Response{
			Status: http.StatusCreated,
			Header: http.Header{"X-Custom": {"original"}},
			Body:   []byte("created"),
		}, nil
	}
	first, replay, err := store.Do(ctx, key, fingerprint, work)
	if err != nil || replay || calls != 1 {
		t.Fatalf("first request replay = %v, err = %v, calls = %d", replay, err, calls)
	}
	first.Body[0] = 'X'
	first.Header.Set("X-Custom", "changed")
	duplicate, replay, err := store.Do(ctx, key, fingerprint, work)
	if err != nil || !replay || calls != 1 || duplicate.Status != http.StatusCreated ||
		string(duplicate.Body) != "created" || duplicate.Header.Get("X-Custom") != "original" {
		t.Fatalf("request replay = %+v, %v, %v, calls = %d", duplicate, replay, err, calls)
	}
	if _, _, err := store.Do(ctx, key, Fingerprint("POST", "/other", nil), work); !errors.Is(err, ErrMismatch) {
		t.Fatalf("different request error = %v, want %v", err, ErrMismatch)
	}
	store.mu.Lock()
	store.entries[key].expires = time.Now().Add(-time.Second)
	store.mu.Unlock()
	if _, replay, err := store.Do(ctx, key, fingerprint, work); err != nil || replay || calls != 2 {
		t.Fatalf("expired request replay = %v, err = %v, calls = %d", replay, err, calls)
	}
}

func TestStoreConcurrentRequests(t *testing.T) {
	store := NewStore(time.Minute)
	ctx := context.Background()
	key := Key{Scope: "caller", Token: "token"}
	fingerprint := Fingerprint("POST", "/resource", nil)
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	firstResult := make(chan error, 1)
	go func() {
		_, _, err := store.Do(ctx, key, fingerprint, func() (Response, error) {
			close(started)
			<-release
			return Response{Status: http.StatusCreated}, nil
		})
		firstResult <- err
	}()
	<-started
	unexpected := errors.New("second work ran")
	work := func() (Response, error) { return Response{}, unexpected }
	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
	defer cancel()
	if _, _, err := store.Do(waitCtx, key, fingerprint, work); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("waiting request error = %v, want deadline exceeded", err)
	}
	if _, _, err := store.Do(ctx, key, Fingerprint("POST", "/other", nil), work); !errors.Is(err, ErrMismatch) {
		t.Fatalf("different in-flight request error = %v, want %v", err, ErrMismatch)
	}
	go unblock()
	response, replay, err := store.Do(ctx, key, fingerprint, work)
	if err != nil || !replay || response.Status != http.StatusCreated {
		t.Fatalf("waiting request = %+v, %v, %v", response, replay, err)
	}
	if err := <-firstResult; err != nil {
		t.Fatal(err)
	}
}

func TestStoreAllowsRetryAfterError(t *testing.T) {
	store := NewStore(time.Minute)
	ctx := context.Background()
	key := Key{Scope: "caller", Token: "token"}
	fingerprint := Fingerprint("POST", "/resource", nil)
	workErr := errors.New("work failed")
	_, _, err := store.Do(ctx, key, fingerprint, func() (Response, error) {
		return Response{}, workErr
	})
	if !errors.Is(err, workErr) {
		t.Fatalf("Do() error = %v, want %v", err, workErr)
	}
	_, replay, err := store.Do(ctx, key, fingerprint, func() (Response, error) {
		return Response{Status: http.StatusCreated}, nil
	})
	if replay || err != nil {
		t.Fatalf("retry replay = %v, err = %v", replay, err)
	}
}

func BenchmarkReplay(b *testing.B) {
	store := NewStore(time.Hour)
	key := Key{Scope: "caller", Token: "request"}
	hash := Fingerprint("POST", "/resources", []byte("{}"))
	create := func() (Response, error) { return Response{Status: 201, Body: []byte(`{"id":"1"}`)}, nil }
	if _, _, err := store.Do(context.Background(), key, hash, create); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, replay, err := store.Do(context.Background(), key, hash, create); err != nil || !replay {
				b.Error("expected replay")
			}
		}
	})
}
