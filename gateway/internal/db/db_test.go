package db

import (
	"database/sql"
	"errors"
	"io"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
)

func TestConnectOpenError(t *testing.T) {
	originalOpen := sqlOpen
	t.Cleanup(func() { sqlOpen = originalOpen })

	openErr := errors.New("boom")
	sqlOpen = func(driverName, dataSourceName string) (*sql.DB, error) {
		if driverName != "postgres" {
			t.Fatalf("driverName = %q, want postgres", driverName)
		}
		if dataSourceName != "postgres://demo" {
			t.Fatalf("dataSourceName = %q, want postgres://demo", dataSourceName)
		}
		return nil, openErr
	}

	_, err := Connect("postgres://demo")
	if !errors.Is(err, openErr) {
		t.Fatalf("err = %v, want wrapped %v", err, openErr)
	}
}

func TestConnectPingErrorClosesDB(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	originalOpen := sqlOpen
	t.Cleanup(func() { sqlOpen = originalOpen })
	sqlOpen = func(driverName, dataSourceName string) (*sql.DB, error) {
		return db, nil
	}

	pingErr := errors.New("ping failed")
	mock.ExpectPing().WillReturnError(pingErr)
	mock.ExpectClose()

	_, err = Connect("postgres://demo")
	if !errors.Is(err, pingErr) {
		t.Fatalf("err = %v, want wrapped %v", err, pingErr)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestConnectSuccess(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	originalOpen := sqlOpen
	t.Cleanup(func() { sqlOpen = originalOpen })
	sqlOpen = func(driverName, dataSourceName string) (*sql.DB, error) {
		return db, nil
	}

	mock.ExpectPing()
	mock.ExpectClose()

	conn, err := Connect("postgres://demo")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if conn != db {
		t.Fatal("Connect returned unexpected db handle")
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("expectations: %v", err)
	}
}

func TestRunMigrationsDriverError(t *testing.T) {
	originalWithInstance := postgresWithInstance
	t.Cleanup(func() { postgresWithInstance = originalWithInstance })

	driverErr := errors.New("driver failed")
	postgresWithInstance = func(conn *sql.DB) (database.Driver, error) {
		return nil, driverErr
	}

	err := RunMigrations(nil, "/tmp/migrations")
	if !errors.Is(err, driverErr) {
		t.Fatalf("err = %v, want wrapped %v", err, driverErr)
	}
}

func TestRunMigrationsNewMigratorError(t *testing.T) {
	originalWithInstance := postgresWithInstance
	originalNewMigrator := newMigrator
	t.Cleanup(func() {
		postgresWithInstance = originalWithInstance
		newMigrator = originalNewMigrator
	})

	postgresWithInstance = func(conn *sql.DB) (database.Driver, error) {
		return stubDriver{}, nil
	}
	newErr := errors.New("new failed")
	newMigrator = func(sourceURL string, driver database.Driver) (migrator, error) {
		if sourceURL != "file:///tmp/migrations" {
			t.Fatalf("sourceURL = %q", sourceURL)
		}
		return nil, newErr
	}

	err := RunMigrations(nil, "/tmp/migrations")
	if !errors.Is(err, newErr) {
		t.Fatalf("err = %v, want wrapped %v", err, newErr)
	}
}

func TestRunMigrationsAcceptsNoChange(t *testing.T) {
	originalWithInstance := postgresWithInstance
	originalNewMigrator := newMigrator
	t.Cleanup(func() {
		postgresWithInstance = originalWithInstance
		newMigrator = originalNewMigrator
	})

	postgresWithInstance = func(conn *sql.DB) (database.Driver, error) {
		return stubDriver{}, nil
	}
	newMigrator = func(sourceURL string, driver database.Driver) (migrator, error) {
		return stubMigrator{upErr: migrate.ErrNoChange}, nil
	}

	if err := RunMigrations(nil, "/tmp/migrations"); err != nil {
		t.Fatalf("RunMigrations: %v", err)
	}
}

func TestRunMigrationsUpError(t *testing.T) {
	originalWithInstance := postgresWithInstance
	originalNewMigrator := newMigrator
	t.Cleanup(func() {
		postgresWithInstance = originalWithInstance
		newMigrator = originalNewMigrator
	})

	postgresWithInstance = func(conn *sql.DB) (database.Driver, error) {
		return stubDriver{}, nil
	}
	upErr := errors.New("up failed")
	newMigrator = func(sourceURL string, driver database.Driver) (migrator, error) {
		return stubMigrator{upErr: upErr}, nil
	}

	err := RunMigrations(nil, "/tmp/migrations")
	if !errors.Is(err, upErr) {
		t.Fatalf("err = %v, want wrapped %v", err, upErr)
	}
}

type stubDriver struct{}

func (stubDriver) Open(string) (database.Driver, error) { return stubDriver{}, nil }
func (stubDriver) Close() error                         { return nil }
func (stubDriver) Lock() error                          { return nil }
func (stubDriver) Unlock() error                        { return nil }
func (stubDriver) Run(io.Reader) error                  { return nil }
func (stubDriver) SetVersion(int, bool) error           { return nil }
func (stubDriver) Version() (int, bool, error)          { return 0, false, nil }
func (stubDriver) Drop() error                          { return nil }

type stubMigrator struct{ upErr error }

func (m stubMigrator) Up() error { return m.upErr }
