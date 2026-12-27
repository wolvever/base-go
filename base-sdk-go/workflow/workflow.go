// Package workflow runs sequential Go steps with local crash recovery.
// A step can run again after a crash before its result is synced. Use idempotent
// remote operations. Keep credentials, file bytes and URLs out of step results.
package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"time"

	basesdk "github.com/wolvever/base-go/base-sdk-go"
)

// Options identifies a workflow and sets its journal and recovery policy.
type Options struct {
	Name, ClientToken, Dir string
	Version                int
	Resume                 bool          // Require an existing journal.
	MaxAge                 time.Duration // Maximum age of an unfinished run. Defaults to 24 hours.
}

type key struct{}

var (
	// ErrBusy reports a locked journal or a step already in progress.
	ErrBusy = errors.New("workflow already running")
	// ErrMismatch reports a change in workflow identity, input or version.
	ErrMismatch = errors.New("IdempotentParameterMismatch: workflow inputs or version changed")
	// ErrExpired reports that the recovery window has ended.
	ErrExpired = errors.New("workflow recovery window expired, verify remote state")
	// ErrHistory reports an invalid journal or an unexpected step order.
	ErrHistory = errors.New("invalid workflow history or step order")
)

type run struct {
	last   string
	file   *os.File
	steps  []entry
	next   int
	used   map[string]bool
	busy   atomic.Bool
	failed error
}

// Run starts or replays a workflow. Reuse the same token, version and input
// for recovery. The caller must scope Dir to its endpoint and account.
func Run[I, O any](ctx context.Context, opts Options, input I, fn func(context.Context, I) (O, error)) (O, error) {
	var zero O
	if opts.Dir == "" || opts.Name == "" || opts.Resume && opts.ClientToken == "" || opts.MaxAge < 0 {
		return zero, errors.New("invalid workflow options")
	}
	if opts.MaxAge == 0 {
		opts.MaxAge = 24 * time.Hour
	}
	token := opts.ClientToken
	if err := basesdk.ValidateClientToken(token); err != nil {
		return zero, err
	}
	if token == "" {
		var err error
		token, err = basesdk.NewClientToken()
		if err != nil {
			return zero, err
		}
	}
	data, err := json.Marshal(input)
	if err != nil {
		return zero, err
	}
	start := entry{Kind: "start", Name: opts.Name, Version: opts.Version, Token: token, Digest: fmt.Sprintf("%x", sha256.Sum256(data)), Time: time.Now().UTC().Unix()}
	f, err := openJournal(opts.Dir, token, opts.Resume)
	if err != nil {
		return zero, err
	}
	defer f.Close()
	w := &run{file: f, used: make(map[string]bool)}
	done, err := w.load(start, opts)
	if err != nil {
		return zero, err
	}
	if done != nil {
		return decode[O](done)
	}
	ctx = context.WithValue(basesdk.WithClientToken(ctx, token), key{}, w)
	out, err := fn(ctx, input)
	if err != nil {
		return zero, fmt.Errorf("workflow %s (%s): %w", opts.Name, token, err)
	}
	if w.failed != nil {
		return zero, w.failed
	}
	if w.next != len(w.steps) {
		return zero, ErrHistory
	}
	if err = w.save("complete", "", out); err != nil {
		return zero, err
	}
	return out, nil
}

// Step replays a typed result or executes fn once in this attempt.
// Step names must be unique and stable. Nested or concurrent steps are rejected.
func Step[T any](ctx context.Context, name string, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	w, ok := ctx.Value(key{}).(*run)
	if !ok || name == "" {
		return zero, errors.New("step requires a workflow and a name")
	}
	if !w.busy.CompareAndSwap(false, true) {
		return zero, ErrBusy
	}
	defer w.busy.Store(false)
	if w.failed != nil {
		return zero, w.failed
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	if w.used[name] {
		w.failed = ErrHistory
		return zero, w.failed
	}
	w.used[name] = true
	if w.next < len(w.steps) {
		e := w.steps[w.next]
		if e.Name != name {
			w.failed = ErrHistory
			return zero, w.failed
		}
		w.next++
		out, err := decode[T](e.Result)
		w.failed = err
		return out, err
	}
	out, err := fn(basesdk.WithStep(ctx, name))
	if err == nil {
		err = w.save("step", name, out)
	}
	if err != nil {
		w.failed = fmt.Errorf("step %s: %w", name, err)
		return zero, w.failed
	}
	return out, nil
}

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	err := json.Unmarshal(raw, &v)
	return v, err
}
