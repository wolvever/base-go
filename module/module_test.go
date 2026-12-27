package module

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type testModule struct {
	start func(context.Context) error
	stop  func(context.Context) error
}

func (m testModule) Start(ctx context.Context) error { return m.start(ctx) }
func (m testModule) Stop(ctx context.Context) error  { return m.stop(ctx) }

func TestManagerOrder(t *testing.T) {
	var steps []string
	stopErr := errors.New("stop failed")
	component := func(name string, err error) testModule {
		return testModule{
			start: func(context.Context) error {
				steps = append(steps, "start "+name)
				return nil
			},
			stop: func(context.Context) error {
				steps = append(steps, "stop "+name)
				return err
			},
		}
	}
	m := New(component("a", nil), component("b", stopErr))
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		if err := m.Start(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Stop(ctx); !errors.Is(err, stopErr) {
		t.Fatalf("Stop() = %v, want %v", err, stopErr)
	}
	if err := m.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if want := []string{"start a", "start b", "stop b", "stop a"}; !slices.Equal(steps, want) {
		t.Fatalf("steps = %v, want %v", steps, want)
	}
}

func TestManagerRollbackAndRetry(t *testing.T) {
	ctx := context.Background()
	startErr := errors.New("start failed")
	stopErr := errors.New("stop failed")
	stops := 0
	m := New(testModule{
		start: func(context.Context) error { return nil },
		stop: func(context.Context) error {
			stops++
			return stopErr
		},
	}, testModule{
		start: func(context.Context) error {
			if stops == 0 {
				return startErr
			}
			return nil
		},
		stop: func(context.Context) error { return nil },
	})
	if err := m.Start(ctx); !errors.Is(err, startErr) || !errors.Is(err, stopErr) {
		t.Fatalf("Start() = %v, want both start and stop errors", err)
	}
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop(ctx); !errors.Is(err, stopErr) || stops != 2 {
		t.Fatalf("Stop() = %v with %d stops, want %v with 2 stops", err, stops, stopErr)
	}
}

func TestManagerRollsBackAfterCancellation(t *testing.T) {
	type key struct{}
	base := context.WithValue(context.Background(), key{}, "value")
	ctx, cancel := context.WithCancel(base)
	defer cancel()
	stopped := false
	m := New(testModule{
		start: func(context.Context) error { cancel(); return nil },
		stop: func(ctx context.Context) error {
			stopped = true
			if ctx.Err() != nil || ctx.Value(key{}) != "value" {
				t.Error("rollback context should keep values and allow cleanup")
			}
			return nil
		},
	}, testModule{
		start: func(context.Context) error { t.Fatal("started after cancellation"); return nil },
	})
	if err := m.Start(ctx); !errors.Is(err, context.Canceled) || !stopped {
		t.Fatalf("Start() = %v, stopped = %v", err, stopped)
	}
}
