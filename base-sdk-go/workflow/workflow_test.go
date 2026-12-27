package workflow

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	basesdk "github.com/wolvever/base-go/base-sdk-go"
)

func TestRecover(t *testing.T) {
	opts := Options{Dir: t.TempDir(), Name: "deploy", Version: 1}
	ctx := context.Background()
	var calls, posts int
	var token, stepID string
	offline := errors.New("offline")
	deploy := func(ctx context.Context, in string) (int, error) {
		token = basesdk.ClientToken(ctx)
		n, err := Step(ctx, "etag", func(ctx context.Context) (int, error) { calls++; return 31, nil })
		if err != nil {
			return 0, err
		}
		return Step(ctx, "publish", func(ctx context.Context) (int, error) {
			posts++
			if posts == 1 {
				stepID = basesdk.StepID(ctx)
				return 0, offline
			}
			if stepID == "" || stepID != basesdk.StepID(ctx) || token != opts.ClientToken {
				t.Fatal("lost step identity")
			}
			return n, nil
		})
	}
	if _, err := Run(ctx, opts, "a", deploy); !errors.Is(err, offline) || token == "" {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(opts.Dir, "*.jsonl"))
	f, err := os.OpenFile(files[0], os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{")
	f.Close()
	opts.ClientToken = token
	opts.Resume = true
	if _, err = Run(ctx, opts, "b", deploy); !errors.Is(err, ErrMismatch) {
		t.Fatal(err)
	}
	opts.MaxAge = time.Nanosecond
	if _, err = Run(ctx, opts, "a", deploy); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	opts.MaxAge = 0
	for range 2 {
		n, err := Run(ctx, opts, "a", deploy)
		if err != nil || n != 31 {
			t.Fatal(n, err)
		}
	}
	if calls != 1 || posts != 2 {
		t.Fatal(calls, posts)
	}
	opts.Version++
	if _, err = Run(ctx, opts, "a", deploy); !errors.Is(err, ErrMismatch) {
		t.Fatal(err)
	}
}

func TestLockAndHistory(t *testing.T) {
	opts := Options{Dir: t.TempDir(), Name: "deploy", ClientToken: "same"}
	ctx := context.Background()
	fn := func(ctx context.Context) (int, error) { return 1, nil }
	_, err := Run(ctx, opts, 0, func(ctx context.Context, _ int) (int, error) {
		if _, err := openJournal(opts.Dir, "same", true); !errors.Is(err, ErrBusy) {
			t.Fatal(err)
		}
		if _, err := Step(ctx, "one", fn); err != nil {
			t.Fatal(err)
		}
		return Step(ctx, "one", fn)
	})
	if !errors.Is(err, ErrHistory) {
		t.Fatal(err)
	}
	_, err = Run(ctx, opts, 0, func(ctx context.Context, _ int) (int, error) { return Step(ctx, "two", fn) })
	if !errors.Is(err, ErrHistory) {
		t.Fatal(err)
	}
}

func TestCommittedRecordCorruption(t *testing.T) {
	opts := Options{Name: "test", Dir: t.TempDir(), ClientToken: "abc"}
	ctx := context.Background()
	fn := func(context.Context, int) (string, error) { return "before", nil }
	if _, err := Run(ctx, opts, 1, fn); err != nil {
		t.Fatal(err)
	}
	names, _ := filepath.Glob(filepath.Join(opts.Dir, "*.jsonl"))
	data, err := os.ReadFile(names[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(names[0], bytes.ReplaceAll(data, []byte("before"), []byte("tampered")), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(ctx, opts, 1, fn); !errors.Is(err, ErrHistory) {
		t.Fatal(err)
	}
}
