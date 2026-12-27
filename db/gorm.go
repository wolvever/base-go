package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/clickhouse"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	_ "modernc.org/sqlite"
)

type DB = gorm.DB

var (
	defaultMu     sync.RWMutex
	defaultDB     *DB
	defaultConfig *Config
)

func DefaultDB() *DB {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return defaultDB
}

func DefaultConfig() *Config {
	defaultMu.RLock()
	defer defaultMu.RUnlock()
	return defaultConfig
}

func SetDefaultDB(dbClient *DB) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultDB = dbClient
}

func SetDefaultConfig(config *Config) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultConfig = config
}

func setDefaults(client *DB, config *Config) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultDB, defaultConfig = client, config
}

func SetDefaultDBWithConfig(config *Config) error {
	client, err := NewDB(config)
	if err != nil {
		return err
	}
	setDefaults(client, config)
	return nil
}

// NewDB opens a database using a background context.
func NewDB(config *Config) (*DB, error) {
	return Open(context.Background(), config)
}

// Open configures the pool and verifies the connection. The caller owns the
// result and closes the pool returned by DB.DB().
func Open(ctx context.Context, config *Config) (*DB, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if config == nil {
		return nil, errors.New("database config is nil")
	}
	resolved := *config
	if err := resolved.resolve(); err != nil {
		return nil, err
	}

	client, err := open(ctx, resolved, "allow")
	if resolved.Driver == DriverPostgreSQL && err != nil &&
		ctx.Err() == nil && strings.Contains(strings.ToLower(err.Error()), "no encryption") {
		client, err = open(ctx, resolved, "prefer")
	}
	if err != nil {
		if contextErr := ctx.Err(); contextErr != nil {
			return nil, contextErr
		}
		return nil, fmt.Errorf("open %s database: %w", resolved.Driver, err)
	}
	return client, nil
}

func open(ctx context.Context, config Config, sslMode string) (*DB, error) {
	gormConfig := &gorm.Config{DisableAutomaticPing: true}
	var client *DB
	var pool *sql.DB
	var err error
	if config.Driver == DriverPostgreSQL {
		client, err = gorm.Open(postgres.New(postgres.Config{
			DSN:                  config.postgresDSN(sslMode),
			PreferSimpleProtocol: true,
		}), gormConfig)
		if err != nil {
			return nil, err
		}
		pool, err = client.DB()
		if err != nil {
			return nil, err
		}
		config.setPool(pool)
	} else {
		var driver, dsn string
		switch config.Driver {
		case DriverMySQL:
			driver, dsn = "mysql", config.mysqlDSN()
		case DriverSQLite:
			driver, dsn = "sqlite", config.DB
		case DriverClickHouse:
			driver, dsn = "clickhouse", config.clickHouseDSN()
		}
		pool, err = sql.Open(driver, dsn)
		if err != nil {
			return nil, err
		}
		config.setPool(pool)

		startup := &startupPool{DB: pool, ctx: ctx}
		var dialector gorm.Dialector
		switch config.Driver {
		case DriverMySQL:
			gormConfig.DisableForeignKeyConstraintWhenMigrating = true
			dialector = mysql.New(mysql.Config{DSN: dsn, Conn: startup})
		case DriverSQLite:
			gormConfig.DisableForeignKeyConstraintWhenMigrating = true
			dialector = sqlite.New(sqlite.Config{DriverName: driver, DSN: dsn, Conn: startup})
		case DriverClickHouse:
			dialector = clickhouse.New(clickhouse.Config{DSN: dsn, Conn: startup})
		}
		client, err = gorm.Open(dialector, gormConfig)
		startup.ctx = nil
		if err != nil {
			_ = pool.Close()
			return nil, err
		}
	}
	if err := pool.PingContext(ctx); err != nil {
		_ = pool.Close()
		return nil, err
	}
	return client, nil
}

// Some dialectors query the server version with a background context during
// initialization. Use the startup context for those queries.
type startupPool struct {
	*sql.DB
	ctx context.Context
}

func (p *startupPool) GetDBConn() (*sql.DB, error) { return p.DB, nil }

func (p *startupPool) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	if p.ctx != nil {
		ctx = p.ctx
	}
	return p.DB.QueryRowContext(ctx, query, args...)
}

func (c Config) setPool(pool *sql.DB) {
	pool.SetMaxOpenConns(c.MaxOpenConns)
	pool.SetMaxIdleConns(c.MaxIdleConns)
	pool.SetConnMaxIdleTime(time.Duration(c.ConnMaxIdleTime) * time.Second)
	pool.SetConnMaxLifetime(time.Duration(c.ConnMaxLifeTime) * time.Second)
}

func (c Config) address() string {
	return net.JoinHostPort(strings.Trim(c.Host, "[]"), strconv.Itoa(c.Port))
}

func (c Config) mysqlDSN() string {
	params := c.DSNParams
	if params == "" {
		params = "charset=utf8&parseTime=True&loc=Local&interpolateParams=true"
	}
	return fmt.Sprintf("%s:%s@tcp(%s)/%s?%s", c.User, c.Password, c.address(), c.DB, params)
}

func (c Config) postgresDSN(sslMode string) string {
	dsn := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.User, c.Password),
		Host:   c.address(),
		Path:   "/" + c.DB,
		// The PostgreSQL dialector reads TimeZone from the DSN before decoding it.
		RawQuery: "sslmode=" + url.QueryEscape(sslMode) + "&TimeZone=Asia/Shanghai",
	}
	return dsn.String()
}

func (c Config) clickHouseDSN() string {
	dsn := url.URL{
		Scheme: "tcp",
		Host:   c.address(),
		Path:   "/" + c.DB,
		User:   url.UserPassword(c.User, c.Password),
	}
	return dsn.String()
}

func closeDB(client *DB) error {
	if client == nil {
		return nil
	}
	pool, err := client.DB()
	if err != nil {
		return err
	}
	return pool.Close()
}
