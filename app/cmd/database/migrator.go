package database

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Anthony-Bible/password-exchange/app/internal/shared/database/migrations"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Migrator defines the interface for database migrations.
type Migrator interface {
	Up() error
	Down() error
	Version() (uint, bool, error)
	Create(name string) error
	Force(version int) error
}

// newMigrationsDir is where `migrate create` writes new files: the directory
// embedded by app/migrations and applied by Up.
var newMigrationsDir = filepath.Join("migrations", "postgres")

// defaultMigrator implements the Migrator interface against Postgres using the
// embedded migrations (golang-migrate ignores the directory argument for them,
// so "" is passed).
type defaultMigrator struct {
	db *sql.DB
}

// NewMigrator creates a new instance of the default Postgres Migrator.
func NewMigrator(db *sql.DB) (Migrator, error) {
	return &defaultMigrator{db: db}, nil
}

func (m *defaultMigrator) Up() error {
	return migrations.Up(m.db, migrations.DialectPostgres, "")
}

func (m *defaultMigrator) Down() error {
	return migrations.Down(m.db, migrations.DialectPostgres, "")
}

func (m *defaultMigrator) Version() (uint, bool, error) {
	return migrations.Version(m.db, migrations.DialectPostgres, "")
}

func (m *defaultMigrator) Force(version int) error {
	return migrations.Force(m.db, migrations.DialectPostgres, "", version)
}

func (m *defaultMigrator) Create(name string) error {
	timestamp := time.Now().Format("20060102150405")
	upFileName := fmt.Sprintf("%s_%s.up.sql", timestamp, name)
	downFileName := fmt.Sprintf("%s_%s.down.sql", timestamp, name)

	dir := newMigrationsDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create migrations directory: %w", err)
	}

	upFile, err := os.Create(filepath.Join(dir, upFileName))
	if err != nil {
		return fmt.Errorf("could not create up migration file: %w", err)
	}
	defer upFile.Close()

	downFile, err := os.Create(filepath.Join(dir, downFileName))
	if err != nil {
		return fmt.Errorf("could not create down migration file: %w", err)
	}
	defer downFile.Close()

	fmt.Printf("Created migration files:\n  %s\n  %s\n", upFileName, downFileName)
	return nil
}
