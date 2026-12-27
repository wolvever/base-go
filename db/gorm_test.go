package db

import (
	"context"
	"errors"
	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/wolvever/base-go/module"
)

func TestOpenInvalidConfig(t *testing.T) {
	for _, config := range []*Config{
		nil,
		{Driver: "other", DB: "test"},
		{Driver: DriverSQLite},
		{Driver: DriverSQLite, DB: ":memory:", MaxOpenConns: -1},
		{Driver: DriverSQLite, DB: ":memory:", ConnMaxIdleTime: -1},
	} {
		if client, err := Open(context.Background(), config); client != nil || err == nil {
			t.Errorf("Open(%+v) = %v, %v, want nil and an error", config, client, err)
		}
	}
}

func TestOpenCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if client, err := Open(ctx, TestConfig()); client != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("Open() = %v, %v, want nil and context cancellation", client, err)
	}
}

func TestOpenMySQLHandshakeDeadline(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().(*net.TCPAddr)
	// The listener leaves the TCP connection open without a MySQL greeting.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	client, err := Open(ctx, &Config{
		Driver: DriverMySQL, Host: address.IP.String(), Port: address.Port,
		User: "test", Password: "test", DB: "test",
	})
	if client != nil || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Open() = %v, %v, want nil and deadline exceeded", client, err)
	}
}

func TestOpenBadPath(t *testing.T) {
	config := TestConfigWithFile(filepath.Join(t.TempDir(), "missing", "test.db"))
	if client, err := Open(context.Background(), config); client != nil || err == nil {
		t.Fatalf("Open() = %v, %v, want nil and an error", client, err)
	}
}

func TestManagedModuleIsolation(t *testing.T) {
	t.Parallel()
	legacyDB := DefaultDB()
	legacyConfig := DefaultConfig()
	config := Config{Driver: DriverSQLite, DB: ":memory:"}
	first, second := NewModule(config), NewModule(config)
	manager := module.New(first, second)
	ctx := context.Background()
	if first.DB() != nil || second.DB() != nil {
		t.Fatal("database available before startup")
	}
	if err := manager.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = manager.Stop(ctx) })
	if err := first.DB().AutoMigrate(&TestModel{}); err != nil {
		t.Fatal(err)
	}
	if second.DB().Migrator().HasTable(&TestModel{}) {
		t.Fatal("second database contains tables from the first database")
	}
	if DefaultDB() != legacyDB || DefaultConfig() != legacyConfig {
		t.Fatal("managed module changed the database defaults")
	}
	pool, err := first.DB().DB()
	if err != nil {
		t.Fatal(err)
	}
	if max := pool.Stats().MaxOpenConnections; max != 1 {
		t.Fatalf("max open connections = %d, want 1", max)
	}
	if err := manager.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if first.DB() != nil || second.DB() != nil || pool.Ping() == nil {
		t.Fatal("database still available after shutdown")
	}
}

func TestOpenTestDBIsolation(t *testing.T) {
	t.Parallel()
	one := OpenTestDB(t, &TestModel{})
	two := OpenTestDB(t, &TestModel{})
	if err := one.Create(&TestModel{Name: "only in first database"}).Error; err != nil {
		t.Fatal(err)
	}
	AssertCount(t, one, &TestModel{}, 1)
	AssertCount(t, two, &TestModel{}, 0)
}

func TestMemoryConnectionDoesNotExpire(t *testing.T) {
	config := Config{Driver: DriverSQLite, DB: ":memory:", ConnMaxLifeTime: 10, ConnMaxIdleTime: 20}
	if err := config.resolve(); err != nil || config.ConnMaxIdleTime != 0 || config.ConnMaxLifeTime != 0 {
		t.Fatalf("in-memory pool = %+v, error = %v", config, err)
	}
}

func TestClickHouseDatabase(t *testing.T) {
	cfg := Config{Host: "localhost", Port: 9000, User: "test", Password: "a&b@123", DB: "analytics"}
	opts, err := clickhouse.ParseDSN(cfg.clickHouseDSN())
	if err != nil || opts.Auth.Database != cfg.DB || opts.Auth.Username != cfg.User || opts.Auth.Password != cfg.Password {
		t.Fatalf("ClickHouse DSN did not preserve config: %v", err)
	}
}
