// Package auth normalizes identities without granting product permissions.
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrDenied hides provider diagnostics and credentials.
var ErrDenied = errors.New("invalid or expired credential")

// Identity describes one verified grant. Subject is scoped to Issuer and Tenant.
type Identity struct {
	Issuer, Subject, Tenant, ClientID, GrantID, TokenID string
	Scopes                                              []string
	ExpiresAt                                           time.Time
}

// Allows matches an exact, case-sensitive scope.
func (i Identity) Allows(scope string) bool {
	for _, s := range i.Scopes {
		if s == scope && scope != "" {
			return true
		}
	}
	return false
}

// Authenticator verifies one trusted credential format.
type Authenticator interface {
	Authenticate(context.Context, *http.Request) (Identity, error)
}

// Bearer accepts exactly one authorization header.
func Bearer(r *http.Request) (string, error) {
	v := r.Header.Values("Authorization")
	if len(v) != 1 {
		return "", ErrDenied
	}
	k, t, ok := strings.Cut(v[0], " ")
	if !ok || !strings.EqualFold(k, "Bearer") || !Valid(t) {
		return "", ErrDenied
	}
	return t, nil
}

// Valid reports whether a value is safe to use as a single bearer credential.
func Valid(t string) bool {
	if t == "" || len(t) > 65536 {
		return false
	}
	for _, c := range t {
		if c < 33 || c > 126 || c == ',' {
			return false
		}
	}
	return true
}

// Token is an access credential. Set IssuedAt when loading a stored token.
// Static keys have no expiry.
type Token struct {
	AccessToken string
	IssuedAt    time.Time
	ExpiresAt   time.Time
}

// RefreshAt returns the start of the final third of the original lifetime.
// Without an issue time, it returns the expiry. Static keys return zero.
func (t Token) RefreshAt() time.Time {
	if t.IssuedAt.IsZero() || !t.IssuedAt.Before(t.ExpiresAt) {
		return t.ExpiresAt
	}
	return t.ExpiresAt.Add(-t.ExpiresAt.Sub(t.IssuedAt) / 3)
}

// CredentialProvider obtains the current token for a single account.
type CredentialProvider interface {
	Token(context.Context) (Token, error)
}

// Source adapts a token function.
type Source func(context.Context) (Token, error)

// Token obtains and validates a credential.
func (s Source) Token(ctx context.Context) (Token, error) {
	if s == nil {
		return Token{}, ErrDenied
	}
	t, e := s(ctx)
	if e != nil {
		return Token{}, e
	}
	if !Valid(t.AccessToken) || !t.ExpiresAt.IsZero() && !time.Now().Before(t.ExpiresAt) {
		return Token{}, ErrDenied
	}
	return t, nil
}

// StaticToken reads a fixed API key.
func StaticToken(key string) Source {
	return func(context.Context) (Token, error) { return Token{AccessToken: key}, nil }
}

// ErrRotationUnknown means the provider may have consumed a single-use token.
// Reset the cache after an explicit login. Never retry the old grant.
var ErrRotationUnknown = errors.New("refresh outcome unknown; sign in again")

// Cache shares one refresh per account. Set Source before first use.
// Use Reset to change the source after login or logout.
type Cache struct {
	Source Source

	mu         sync.Mutex
	generation uint64
	current    Token
	next       time.Time
	pending    *refresh
	failure    error
}

type refresh struct {
	done chan struct{}
	err  error
}

// Reset discards the previous login and rejects results still in flight.
// Pass nil on logout.
func (c *Cache) Reset(source Source) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	c.Source = source
	c.current = Token{}
	c.next = time.Time{}
	c.failure = nil
	if c.pending != nil {
		close(c.pending.done)
		c.pending = nil
	}
}

// Token refreshes on demand in the last third of the token's lifetime.
// If the issue time is unknown, the lifetime starts when the source returns.
func (c *Cache) Token(ctx context.Context) (Token, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	generation := c.generation
	for {
		if err := ctx.Err(); err != nil {
			return Token{}, err
		}
		if c.failure != nil {
			return Token{}, c.failure
		}
		if c.current.AccessToken != "" && (c.next.IsZero() || time.Now().Before(c.next)) {
			return c.current, nil
		}
		wait := c.pending
		if wait == nil {
			break
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-wait.done:
		}
		c.mu.Lock()
		if generation != c.generation {
			return Token{}, ErrDenied
		}
		// A cancelled leader must not cancel callers with independent contexts.
		if wait.err != nil && !errors.Is(wait.err, context.Canceled) && !errors.Is(wait.err, context.DeadlineExceeded) {
			return Token{}, wait.err
		}
	}
	t, err := c.load(ctx)
	if generation != c.generation {
		return Token{}, ErrDenied
	}
	if errors.Is(err, ErrRotationUnknown) {
		c.failure = ErrRotationUnknown
	}
	if !t.ExpiresAt.IsZero() {
		if now := time.Now(); t.IssuedAt.IsZero() || t.IssuedAt.After(now) {
			t.IssuedAt = now
		}
	}
	c.current = t
	c.next = t.RefreshAt()
	return t, err
}

// Release the lock around provider I/O. Reset may close this refresh first.
func (c *Cache) load(ctx context.Context) (token Token, err error) {
	source := c.Source
	call := &refresh{done: make(chan struct{})}
	c.pending = call
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.pending == call {
			call.err = err
			close(call.done)
			c.pending = nil
		}
	}()
	return source.Token(ctx)
}

// Reject invalidates only the rejected version. A concurrent refresh wins.
func (c *Cache) Reject(old string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current.AccessToken == old {
		c.current = Token{}
	}
}

// Signer restricts credentials to a configured TLS origin.
func Signer(origin string, p CredentialProvider) func(*http.Request) error {
	u, err := url.Parse(origin)
	return func(r *http.Request) error {
		if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || r.URL.Scheme != "https" || !strings.EqualFold(u.Host, r.URL.Host) || r.URL.User != nil || r.Host != "" && !strings.EqualFold(r.Host, u.Host) || p == nil {
			return ErrDenied
		}
		t, e := p.Token(r.Context())
		if e != nil {
			return e
		}
		if !Valid(t.AccessToken) || !t.ExpiresAt.IsZero() && !time.Now().Before(t.ExpiresAt) {
			return ErrDenied
		}
		r.Header.Set("Authorization", "Bearer "+t.AccessToken)
		return nil
	}
}
