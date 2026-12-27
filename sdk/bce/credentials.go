package bce

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Credentials holds BCE keys and an optional session token. A zero ExpiresAt
// means the provider credentials remain valid for this signer's lifetime.
type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	ExpiresAt       time.Time
}

// CredentialProvider retrieves BCE credentials for signing API requests.
// The signer caches them and shares one refresh among concurrent callers.
type CredentialProvider func(context.Context) (Credentials, error)

func validateCredentials(creds Credentials) error {
	if !isScopePart(creds.AccessKeyID) || !isCredential(creds.SecretAccessKey) {
		return errors.New("BCE V2 requires valid access and secret keys")
	}
	if creds.SessionToken != "" && !isCredential(creds.SessionToken) {
		return errors.New("invalid BCE session token")
	}
	return nil
}

type signingCredentials struct {
	Credentials
	key atomic.Pointer[bceSigningKey]
}

type bceSigningKey struct {
	day, prefix, key string
}

func (creds *signingCredentials) signingKey(day, scope string) *bceSigningKey {
	if key := creds.key.Load(); key != nil && key.day == day {
		return key
	}
	prefix := "bce-auth-v2/" + creds.AccessKeyID + "/" + day + scope
	key := &bceSigningKey{day: day, prefix: prefix, key: bceHMAC(creds.SecretAccessKey, prefix)}
	creds.key.Store(key)
	return key
}

type credentialCache struct {
	provider CredentialProvider
	now      func() time.Time

	mu        sync.Mutex
	creds     *signingCredentials
	refreshAt time.Time
	pending   *credentialRefresh
}

type credentialRefresh struct {
	done     chan struct{}
	creds    *signingCredentials
	err      error
	canceled bool
}

func (cache *credentialCache) get(ctx context.Context) (*signingCredentials, error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		cache.mu.Lock()
		if cache.creds != nil && (cache.refreshAt.IsZero() || cache.now().Before(cache.refreshAt)) {
			creds := cache.creds
			cache.mu.Unlock()
			return creds, nil
		}
		pending := cache.pending
		if pending == nil {
			refresh := &credentialRefresh{done: make(chan struct{})}
			cache.pending = refresh
			cache.mu.Unlock()
			return cache.refresh(ctx, refresh)
		}
		cache.mu.Unlock()
		select {
		case <-pending.done:
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if pending.canceled {
				continue
			}
			return pending.creds, pending.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (cache *credentialCache) refresh(ctx context.Context, refresh *credentialRefresh) (*signingCredentials, error) {
	creds, err := cache.provider(ctx)
	if err == nil {
		err = validateCredentials(creds)
	}
	now := cache.now()
	if err == nil && !creds.ExpiresAt.IsZero() && !creds.ExpiresAt.After(now) {
		err = errors.New("BCE credential provider returned expired credentials")
	}

	cache.mu.Lock()
	if err == nil {
		cache.creds = &signingCredentials{Credentials: creds}
		cache.refreshAt = time.Time{}
		if !creds.ExpiresAt.IsZero() {
			lead := min(time.Minute, creds.ExpiresAt.Sub(now)/10)
			cache.refreshAt = creds.ExpiresAt.Add(-lead)
		}
	} else if cache.creds != nil && cache.creds.ExpiresAt.After(now) {
		// A temporary provider failure must not invalidate a usable session.
		cache.refreshAt = now.Add(min(time.Second, cache.creds.ExpiresAt.Sub(now)))
		err = nil
	} else {
		cache.creds = nil
	}
	refresh.creds, refresh.err = cache.creds, err
	refresh.canceled = err != nil && ctx.Err() != nil
	cache.pending = nil
	close(refresh.done)
	cache.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return refresh.creds, refresh.err
}
