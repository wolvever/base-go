package db

import (
	"context"
	"fmt"
	"sync"

	"github.com/spf13/viper"
)

const defaultName = "DB"

type Module struct {
	Name   string
	Config *Config
	DB     *DB
}

func (m *Module) ConfigKey() string {
	if m.Name == "" {
		m.Name = defaultName
	}
	return m.Name
}

func (m *Module) Initialize() error {
	return m.open(m.Config)
}

func (m *Module) Close() {
	if m.DB == nil {
		return
	}
	defaultMu.Lock()
	if defaultDB == m.DB {
		defaultDB, defaultConfig = nil, nil
	}
	defaultMu.Unlock()
	_ = closeDB(m.DB)
	m.DB = nil
}

func (m *Module) Reload() error {
	return m.open(nil)
}

func (m *Module) open(config *Config) error {
	if config == nil {
		if err := viper.UnmarshalKey(m.ConfigKey(), &config); err != nil {
			return fmt.Errorf("read database config: %w", err)
		}
	}
	client, err := NewDB(config)
	if err != nil {
		return err
	}
	oldDB := m.DB
	m.DB, m.Config = client, config
	setDefaults(client, config)
	return closeDB(oldDB)
}

// ManagedModule owns a database for use with module.Manager. It opens its
// connection from explicit configuration and publishes it through DB.
type ManagedModule struct {
	config Config
	mu     sync.RWMutex
	client *DB
}

// NewModule creates a module whose database becomes available after Start.
func NewModule(config Config) *ManagedModule {
	return &ManagedModule{config: config}
}

func (m *ManagedModule) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.client != nil {
		return nil
	}
	client, err := Open(ctx, &m.config)
	if err != nil {
		return err
	}
	m.client = client
	return nil
}

// DB returns the current connection, or nil before Start and after Stop.
func (m *ManagedModule) DB() *DB {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.client
}

func (m *ManagedModule) Stop(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	client := m.client
	m.client = nil

	return closeDB(client)
}
