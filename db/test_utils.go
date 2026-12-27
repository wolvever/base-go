package db

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"gorm.io/gorm"
)

// TestDB creates a new SQLite database connection for testing
func TestDB(t *testing.T) (*DB, func()) {
	t.Helper()
	// Create a temporary directory for the test database
	tempDir, err := os.MkdirTemp("", "test-db-*")
	if err != nil {
		t.Fatalf("Failed to create temp directory: %v", err)
	}

	dbPath := filepath.Join(tempDir, "test.db")

	config := &Config{
		Driver:       DriverSQLite,
		DB:           dbPath,
		MaxIdleConns: 1,
		MaxOpenConns: 1,
	}

	db, err := NewDB(config)
	if err != nil {
		os.RemoveAll(tempDir)
		t.Fatalf("Failed to create test database: %v", err)
	}

	// Cleanup function
	cleanup := func() {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			sqlDB.Close()
		}
		os.RemoveAll(tempDir)
	}

	return db, cleanup
}

// TestDBWithMigrations creates a test database and runs migrations
func TestDBWithMigrations(t *testing.T, models ...interface{}) (*DB, func()) {
	t.Helper()
	db, cleanup := TestDB(t)

	if err := db.AutoMigrate(models...); err != nil {
		cleanup()
		t.Fatalf("Failed to run migrations: %v", err)
	}

	return db, cleanup
}

// TestDBInMemory creates an in-memory SQLite database for testing
func TestDBInMemory(t *testing.T) (*DB, func()) {
	t.Helper()
	return openTestDB(t)
}

// TestDBInMemoryWithMigrations creates an in-memory test database and runs migrations
func TestDBInMemoryWithMigrations(t *testing.T, models ...interface{}) (*DB, func()) {
	t.Helper()
	return openTestDB(t, models...)
}

// OpenTestDB creates a private in-memory SQLite database for a test or benchmark.
// It migrates the given models and closes the database when the test ends.
func OpenTestDB(t testing.TB, models ...any) *DB {
	t.Helper()
	client, _ := openTestDB(t, models...)
	return client
}

func openTestDB(t testing.TB, models ...any) (*DB, func()) {
	t.Helper()
	client, err := NewDB(TestConfig())
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	cleanup := sync.OnceFunc(func() {
		if err := closeDB(client); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})
	t.Cleanup(cleanup)
	if len(models) > 0 {
		if err := client.AutoMigrate(models...); err != nil {
			t.Fatalf("migrate test database: %v", err)
		}
	}
	return client, cleanup
}

// WithTestDB runs a test function with a test database
func WithTestDB(t *testing.T, fn func(*testing.T, *DB)) {
	db, cleanup := TestDB(t)
	defer cleanup()
	fn(t, db)
}

// WithTestDBMigrations runs a test function with a test database and migrations
func WithTestDBMigrations(t *testing.T, models []interface{}, fn func(*testing.T, *DB)) {
	db, cleanup := TestDBWithMigrations(t, models...)
	defer cleanup()
	fn(t, db)
}

// TestTransaction creates a transaction for testing and rolls it back after the test
func TestTransaction(t *testing.T, db *DB, fn func(*testing.T, *gorm.DB)) {
	t.Helper()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin test transaction: %v", tx.Error)
	}
	defer tx.Rollback()
	fn(t, tx)
}

// AssertNoError asserts that there is no error
func AssertNoError(t *testing.T, err error, msg string) {
	if err != nil {
		t.Fatalf("%s: %v", msg, err)
	}
}

// AssertCount asserts the count of records in a table
func AssertCount(t *testing.T, db *DB, model interface{}, expected int64) {
	var count int64
	if err := db.Model(model).Count(&count).Error; err != nil {
		t.Fatalf("Failed to count records: %v", err)
	}
	if count != expected {
		t.Errorf("Expected %d records, got %d", expected, count)
	}
}

// TestConfig returns a test configuration for SQLite
func TestConfig() *Config {
	return &Config{
		Driver:       DriverSQLite,
		DB:           ":memory:",
		MaxIdleConns: 1,
		MaxOpenConns: 1,
	}
}

// TestConfigWithFile returns a test configuration for SQLite with a file
func TestConfigWithFile(dbPath string) *Config {
	return &Config{
		Driver:       DriverSQLite,
		DB:           dbPath,
		MaxIdleConns: 1,
		MaxOpenConns: 1,
	}
}

// ResetDefaultDB installs a test database for legacy code. Use it only in tests
// that run in series.
func ResetDefaultDB(t *testing.T) func() {
	t.Helper()
	testConfig := TestConfig()
	testDB, closeTestDB := openTestDB(t)
	defaultMu.Lock()
	originalDB, originalConfig := defaultDB, defaultConfig
	defaultDB, defaultConfig = testDB, testConfig
	defaultMu.Unlock()
	cleanup := sync.OnceFunc(func() {
		setDefaults(originalDB, originalConfig)
		closeTestDB()
	})
	t.Cleanup(cleanup)
	return cleanup
}

// ExampleUsage shows how to use the test utilities
func ExampleUsage() {
	// Example 1: Simple test with database
	// func TestMyFunction(t *testing.T) {
	//     db, cleanup := TestDB(t)
	//     defer cleanup()
	//
	//     // Use db for testing
	// }

	// Example 2: Test with migrations
	// func TestMyModel(t *testing.T) {
	//     db, cleanup := TestDBWithMigrations(t, &MyModel{})
	//     defer cleanup()
	//
	//     // Use db for testing
	// }

	// Example 3: In-memory database
	// func TestFastOperation(t *testing.T) {
	//     db, cleanup := TestDBInMemory(t)
	//     defer cleanup()
	//
	//     // Use db for testing
	// }

	// Example 4: With helper function
	// func TestWithHelper(t *testing.T) {
	//     WithTestDB(t, func(t *testing.T, db *DB) {
	//         // Use db for testing
	//     })
	// }
}

// BenchmarkExample shows how to use test utilities in benchmarks
func BenchmarkExample(b *testing.B) {
	client := OpenTestDB(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var result int
		if err := client.Raw("SELECT 1").Scan(&result).Error; err != nil {
			b.Fatal(err)
		}
	}
}

// MockDBError creates a mock database that returns errors
type MockDBError struct {
	*gorm.DB
	Error error
}

// CreateMockDBWithError creates a mock database that returns the specified error
func CreateMockDBWithError(err error) *MockDBError {
	return &MockDBError{
		DB:    &gorm.DB{},
		Error: err,
	}
}

// TableMigration is a helper to run migrations for specific tables
func TableMigration(t *testing.T, db *DB, tables ...interface{}) {
	for _, table := range tables {
		if err := db.AutoMigrate(table); err != nil {
			t.Fatalf("Failed to migrate table %T: %v", table, err)
		}
	}
}

// TruncateTable truncates a table for testing
func TruncateTable(t *testing.T, db *DB, tableName string) {
	switch db.Dialector.Name() {
	case "sqlite":
		if err := db.Exec(fmt.Sprintf("DELETE FROM %s", tableName)).Error; err != nil {
			t.Fatalf("Failed to truncate table %s: %v", tableName, err)
		}
	default:
		if err := db.Exec(fmt.Sprintf("TRUNCATE TABLE %s", tableName)).Error; err != nil {
			t.Fatalf("Failed to truncate table %s: %v", tableName, err)
		}
	}
}
