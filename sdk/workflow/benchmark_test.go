package workflow

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

func benchmarkDeploy(ctx context.Context, input string) (string, error) {
	return Step(ctx, "create", func(context.Context) (string, error) { return input, nil })
}

func BenchmarkWorkflowRun(b *testing.B) {
	opts := Options{Name: "deploy", Version: 1, Dir: b.TempDir()}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		opts.ClientToken = fmt.Sprintf("run-%d", i)
		if _, err := Run(context.Background(), opts, "input", benchmarkDeploy); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkWorkflowReplay(b *testing.B) {
	opts := Options{Name: "deploy", Version: 1, Dir: b.TempDir(), ClientToken: "replay"}
	if _, err := Run(context.Background(), opts, "input", benchmarkDeploy); err != nil {
		b.Fatal(err)
	}
	opts.Resume = true
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := Run(context.Background(), opts, "input", benchmarkDeploy); err != nil {
			b.Fatal(err)
		}
	}
}

// Measure the common scan with 100 retained journals and no expired entries.
func BenchmarkWorkflowPrune(b *testing.B) {
	dir := b.TempDir()
	for i := 0; i < 100; i++ {
		if err := os.WriteFile(journalPath(dir, fmt.Sprint(i)), nil, 0600); err != nil {
			b.Fatal(err)
		}
	}
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		Prune(dir, cutoff)
	}
}
