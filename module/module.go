// Package module starts and stops application components in dependency order.
package module

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Module owns a resource. Start must release any resources it acquires before
// returning an error. Stop releases the resources of a successful Start.
type Module interface {
	Start(context.Context) error
	Stop(context.Context) error
}

// Manager starts modules in registration order and stops them in reverse order.
// It serializes calls to Start and Stop.
type Manager struct {
	mu      sync.Mutex
	modules []Module
	started int
}

// New creates a manager. Register dependencies before the modules that use them.
func New(modules ...Module) *Manager {
	return &Manager{modules: append([]Module(nil), modules...)}
}

// Start starts each module. If a start fails or ctx is canceled, it stops the
// modules that already started, using a context that retains values from ctx.
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}
	for m.started < len(m.modules) {
		i := m.started
		component := m.modules[i]
		if component == nil {
			return errors.Join(fmt.Errorf("module %d is nil", i), m.stop(context.WithoutCancel(ctx)))
		}
		if err := component.Start(ctx); err != nil {
			return errors.Join(fmt.Errorf("start module %d (%T): %w", i, component, err), m.stop(context.WithoutCancel(ctx)))
		}
		m.started++
		if err := ctx.Err(); err != nil {
			return errors.Join(err, m.stop(context.WithoutCancel(ctx)))
		}
	}
	return nil
}

// Stop calls every started module, even when a stop returns an error.
func (m *Manager) Stop(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stop(ctx)
}

func (m *Manager) stop(ctx context.Context) error {
	var errs []error
	for m.started > 0 {
		m.started--
		i := m.started
		component := m.modules[i]
		if err := component.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("stop module %d (%T): %w", i, component, err))
		}
	}
	return errors.Join(errs...)
}
