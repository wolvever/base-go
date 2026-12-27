package idempotence

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net/http"
	"sync"
	"time"
)

const defaultTTL = 24 * time.Hour

var (
	ErrMismatch   = errors.New("idempotence key has a different request")
	ErrIncomplete = errors.New("idempotence operation did not complete")
)

// Key separates caller scopes so two callers can use the same token.
type Key struct {
	Scope string
	Token string
}

// Response is the HTTP response stored for a request.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

func (r Response) clone() Response {
	return Response{Status: r.Status, Header: r.Header.Clone(), Body: bytes.Clone(r.Body)}
}

type entry struct {
	fingerprint [sha256.Size]byte
	done        chan struct{}
	expires     time.Time
	response    Response
	err         error
}

// Store holds in-flight and completed requests within one process.
type Store struct {
	mu        sync.Mutex
	ttl       time.Duration
	entries   map[Key]*entry
	nextSweep time.Time
}

// NewStore creates a store with the given retention time after each completion.
// A nonpositive ttl selects 24 hours.
func NewStore(ttl time.Duration) *Store {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Store{ttl: ttl, entries: make(map[Key]*entry)}
}

// Fingerprint identifies the parameters of an HTTP request.
func Fingerprint(method, target string, body []byte) [sha256.Size]byte {
	digest := sha256.New()
	var size [8]byte
	for _, part := range []string{method, target} {
		binary.BigEndian.PutUint64(size[:], uint64(len(part)))
		digest.Write(size[:])
		digest.Write([]byte(part))
	}
	digest.Write(body)
	var result [sha256.Size]byte
	digest.Sum(result[:0])
	return result
}

// Do runs work for the first request with key. Concurrent requests with the
// same fingerprint wait for that work. The second result reports a replay.
// A failed or interrupted operation releases its key for a later request.
func (s *Store) Do(ctx context.Context, key Key, fingerprint [sha256.Size]byte, work func() (Response, error)) (Response, bool, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, false, err
	}
	now := time.Now()
	s.mu.Lock()
	if !now.Before(s.nextSweep) {
		for candidate, entry := range s.entries {
			if entry.expired(now) {
				delete(s.entries, candidate)
			}
		}
		s.nextSweep = now.Add(s.ttl)
	}
	if current := s.entries[key]; current != nil && !current.expired(now) {
		s.mu.Unlock()
		if current.fingerprint != fingerprint {
			return Response{}, false, ErrMismatch
		}
		select {
		case <-current.done:
			return current.response.clone(), true, current.err
		case <-ctx.Done():
			return Response{}, false, ctx.Err()
		}
	}
	current := &entry{fingerprint: fingerprint, done: make(chan struct{}), err: ErrIncomplete}
	s.entries[key] = current
	s.mu.Unlock()

	defer s.finish(key, current)
	response, err := work()
	current.response, current.err = response.clone(), err
	return response, false, err
}

func (e *entry) expired(now time.Time) bool {
	return !e.expires.IsZero() && !now.Before(e.expires)
}

func (s *Store) finish(key Key, current *entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if current.err != nil {
		delete(s.entries, key)
	} else {
		current.expires = time.Now().Add(s.ttl)
	}
	close(current.done)
}
