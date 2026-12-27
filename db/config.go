package db

import (
	"errors"
	"fmt"
	"math"
	"os"
	"time"
)

const (
	DriverMySQL      = "MySQL"
	DriverSQLite     = "SQLite"
	DriverPostgreSQL = "PostgreSQL"
	DriverClickHouse = "ClickHouse"
)

type Config struct {
	Driver          string
	Host            string
	Port            int
	User            string
	Password        string
	DSNParams       string
	ConnMaxIdleTime int
	ConnMaxLifeTime int
	MaxIdleConns    int
	MaxOpenConns    int
	DB              string
	AutoMigrate     bool
}

func (c *Config) resolve() error {
	if c.Driver == "" {
		c.Driver = DriverMySQL
	}
	if c.DB == "" {
		return errors.New("DBConfig.DB is empty")
	}
	if c.MaxIdleConns < 0 || c.MaxOpenConns < 0 {
		return errors.New("database pool limits must be nonnegative")
	}
	const maxSeconds = math.MaxInt64 / int64(time.Second)
	if c.ConnMaxIdleTime < 0 || int64(c.ConnMaxIdleTime) > maxSeconds ||
		c.ConnMaxLifeTime < 0 || int64(c.ConnMaxLifeTime) > maxSeconds {
		return errors.New("database pool durations are out of range")
	}

	var passwordEnv string
	switch c.Driver {
	case DriverSQLite:
		if c.DB == ":memory:" {
			// Each SQLite connection has its own in-memory database.
			c.MaxIdleConns = 1
			c.MaxOpenConns = 1
			c.ConnMaxIdleTime, c.ConnMaxLifeTime = 0, 0
		}
		return nil
	case DriverMySQL:
		passwordEnv = "KL_MYSQL_PASSWORD"
	case DriverPostgreSQL:
		passwordEnv = "KL_PGSQL_PASSWORD"
	case DriverClickHouse:
		passwordEnv = "KL_CLICKHOUSE_PASSWORD"
	default:
		return fmt.Errorf("unsupported database driver %q", c.Driver)
	}
	if password := os.Getenv(passwordEnv); password != "" {
		c.Password = password
	}
	if c.Host == "" {
		return errors.New("DBConfig.Host is empty")
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("DBConfig.Port must be between 1 and 65535")
	}
	if c.User == "" {
		return errors.New("DBConfig.User is empty")
	}
	if c.Password == "" {
		return errors.New("DBConfig.Password is empty")
	}
	return nil
}
