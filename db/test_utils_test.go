package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"gorm.io/gorm"
)

// TestModel is a sample model for testing
type TestModel struct {
	ID        uint   `gorm:"primarykey"`
	Name      string `gorm:"size:255;not null"`
	Value     int    `gorm:"default:0"`
	CreatedAt time.Time
	UpdatedAt time.Time
}

func TestTestDB(t *testing.T) {
	db, cleanup := TestDB(t)
	defer cleanup()

	// Test that database connection is valid
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("Failed to get sql.DB: %v", err)
	}

	if err := sqlDB.Ping(); err != nil {
		t.Fatalf("Failed to ping database: %v", err)
	}
}

func TestTestDBWithMigrations(t *testing.T) {
	db, cleanup := TestDBWithMigrations(t, &TestModel{})
	defer cleanup()

	// Create a record
	model := &TestModel{
		Name:  "test",
		Value: 100,
	}

	if err := db.Create(model).Error; err != nil {
		t.Fatalf("Failed to create record: %v", err)
	}

	// Verify record was created
	var count int64
	db.Model(&TestModel{}).Count(&count)
	if count != 1 {
		t.Errorf("Expected 1 record, got %d", count)
	}
}

func TestTestDBInMemory(t *testing.T) {
	db, cleanup := TestDBInMemory(t)
	defer cleanup()

	// Test that in-memory database works
	if err := db.Exec("CREATE TABLE test (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatalf("Failed to create table: %v", err)
	}

	if err := db.Exec("INSERT INTO test (id) VALUES (1)").Error; err != nil {
		t.Fatalf("Failed to insert record: %v", err)
	}

	var count int64
	db.Raw("SELECT COUNT(*) FROM test").Scan(&count)
	if count != 1 {
		t.Errorf("Expected 1 record, got %d", count)
	}
}

func TestWithTestDB(t *testing.T) {
	WithTestDB(t, func(t *testing.T, db *DB) {
		// Test within the helper function
		if db == nil {
			t.Fatal("Database should not be nil")
		}

		sqlDB, err := db.DB()
		if err != nil {
			t.Fatalf("Failed to get sql.DB: %v", err)
		}

		if err := sqlDB.Ping(); err != nil {
			t.Fatalf("Failed to ping database: %v", err)
		}
	})
}

func TestWithTestDBMigrations(t *testing.T) {
	models := []interface{}{&TestModel{}}

	WithTestDBMigrations(t, models, func(t *testing.T, db *DB) {
		// Create multiple records
		for i := 0; i < 5; i++ {
			model := &TestModel{
				Name:  "test",
				Value: i * 10,
			}
			if err := db.Create(model).Error; err != nil {
				t.Fatalf("Failed to create record: %v", err)
			}
		}

		// Verify records
		AssertCount(t, db, &TestModel{}, 5)
	})
}

func TestTestTransaction(t *testing.T) {
	db, cleanup := TestDBWithMigrations(t, &TestModel{})
	defer cleanup()

	// Create a record outside transaction
	model := &TestModel{Name: "outside", Value: 50}
	db.Create(model)

	TestTransaction(t, db, func(t *testing.T, tx *gorm.DB) {
		// Create a record inside transaction
		txModel := &TestModel{Name: "inside", Value: 100}
		if err := tx.Create(txModel).Error; err != nil {
			t.Fatalf("Failed to create record in transaction: %v", err)
		}

		// Verify record exists in transaction
		var count int64
		tx.Model(&TestModel{}).Where("name = ?", "inside").Count(&count)
		if count != 1 {
			t.Errorf("Expected 1 record in transaction, got %d", count)
		}
	})

	// Verify transaction was rolled back
	var count int64
	db.Model(&TestModel{}).Where("name = ?", "inside").Count(&count)
	if count != 0 {
		t.Errorf("Expected 0 records after rollback, got %d", count)
	}

	// Verify original record still exists
	db.Model(&TestModel{}).Where("name = ?", "outside").Count(&count)
	if count != 1 {
		t.Errorf("Expected 1 record outside transaction, got %d", count)
	}
}

func TestAssertNoError(t *testing.T) {
	// This should pass
	AssertNoError(t, nil, "No error should pass")

	// We can't test the failure case directly as it would fail the test
}

func TestAssertCount(t *testing.T) {
	db, cleanup := TestDBWithMigrations(t, &TestModel{})
	defer cleanup()

	// Create records
	for i := 0; i < 3; i++ {
		model := &TestModel{Name: "test", Value: i}
		db.Create(model)
	}

	// This should pass
	AssertCount(t, db, &TestModel{}, 3)
}

func TestResetDefaultDB(t *testing.T) {
	// Save original default DB
	originalDB := DefaultDB()
	originalConfig := DefaultConfig()

	// Reset to test DB
	cleanup := ResetDefaultDB(t)

	// Verify default DB was changed
	if DefaultDB() == originalDB {
		t.Error("Default DB should have been changed")
	}

	// Verify it's a SQLite database
	if DefaultConfig().Driver != DriverSQLite {
		t.Errorf("Expected SQLite driver, got %s", DefaultConfig().Driver)
	}

	// Cleanup should restore original
	cleanup()

	// Verify original was restored
	if DefaultDB() != originalDB {
		t.Error("Original default DB should have been restored")
	}
	if DefaultConfig() != originalConfig {
		t.Error("Original default config should have been restored")
	}
}

func TestTableMigration(t *testing.T) {
	db, cleanup := TestDB(t)
	defer cleanup()

	// Run migration for specific table
	TableMigration(t, db, &TestModel{})

	// Verify table exists by creating a record
	model := &TestModel{Name: "test", Value: 123}
	if err := db.Create(model).Error; err != nil {
		t.Fatalf("Failed to create record after migration: %v", err)
	}
}

func TestTruncateTable(t *testing.T) {
	db, cleanup := TestDBWithMigrations(t, &TestModel{})
	defer cleanup()

	// Create records
	for i := 0; i < 5; i++ {
		model := &TestModel{Name: "test", Value: i}
		db.Create(model)
	}

	// Verify records exist
	var count int64
	db.Model(&TestModel{}).Count(&count)
	if count != 5 {
		t.Fatalf("Expected 5 records before truncate, got %d", count)
	}

	// Truncate table
	TruncateTable(t, db, "test_models")

	// Verify table is empty
	db.Model(&TestModel{}).Count(&count)
	if count != 0 {
		t.Errorf("Expected 0 records after truncate, got %d", count)
	}
}

func BenchmarkTestDB(b *testing.B) {
	config := TestConfigWithFile(filepath.Join(b.TempDir(), "bench.db"))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		client, err := Open(context.Background(), config)
		if err != nil {
			b.Fatal(err)
		}
		if err := closeDB(client); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTestDBInMemory(b *testing.B) {
	config := TestConfig()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		client, err := Open(context.Background(), config)
		if err != nil {
			b.Fatal(err)
		}
		if err := closeDB(client); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSQLiteRead(b *testing.B) {
	client := OpenTestDB(b, &TestModel{})
	row := TestModel{Name: "row"}
	if err := client.Create(&row).Error; err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		var result TestModel
		if err := client.First(&result, row.ID).Error; err != nil {
			b.Fatal(err)
		}
	}
}
