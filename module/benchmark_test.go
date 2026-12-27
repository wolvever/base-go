package module

import (
	"context"
	"testing"
)

func BenchmarkModuleLifecycle(b *testing.B) {
	noop := func(context.Context) error { return nil }
	m := testModule{start: noop, stop: noop}
	manager := New(m, m, m, m)
	ctx := context.Background()
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if err := manager.Start(ctx); err != nil {
			b.Fatal(err)
		}
		if err := manager.Stop(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
