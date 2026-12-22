/*
Copyright © 2022 NAME HERE <EMAIL ADDRESS>
*/
package database

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"

	"github.com/Anthony-Bible/password-exchange/app/cmd"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/config"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/database/dsn"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/database/migrations"
	"github.com/Anthony-Bible/password-exchange/app/internal/shared/logging"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	migrator Migrator
	cfg      Config
	// exitProcess is a variable to allow mocking in tests.
	exitProcess = os.Exit
	// runDatabaseServer is a variable to allow mocking in tests.
	runDatabaseServer = func() {
		logging.Info().Msg("Starting database server...")
		cfg.startServer()
	}
)

// databaseCmd represents the database command.
var databaseCmd = &cobra.Command{
	Use:   "database",
	Short: "Database management and server",
	Long:  `Manage database migrations and start the database server.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		// Only initialize if we are not in a test where migrator might be mocked
		if migrator == nil {
			if err := initConfigAndMigrator(); err != nil {
				return err
			}
		}
		return nil
	},
	Run: func(cmd *cobra.Command, args []string) {
		if err := runAutoMigrations(); err != nil {
			logging.Error().Err(err).Msg("Failed to run auto-migrations")
			exitProcess(1)
			return
		}
		runDatabaseServer()
	},
}

// runAutoMigrations executes pending migrations if AutoMigrate is enabled.
func runAutoMigrations() error {
	if !cfg.PassConfig.AutoMigrate {
		return nil
	}

	if migrator == nil {
		return errors.New("migrator not initialized")
	}

	logging.Info().Msg("Running auto-migrations...")
	if err := migrator.Up(); err != nil {
		return fmt.Errorf("error running auto-migrations: %w", err)
	}

	return nil
}

// migrateCmd represents the migrate command.
var migrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Manage database migrations",
	Long:  `Manage database migrations using golang-migrate.`,
}

var migrateUpCmd = &cobra.Command{
	Use:   "up",
	Short: "Apply all pending migrations",
	RunE: func(cmd *cobra.Command, args []string) error {
		if migrator == nil {
			return errors.New("migrator not initialized")
		}
		return migrator.Up()
	},
}

var migrateDownCmd = &cobra.Command{
	Use:   "down",
	Short: "Roll back the last migration",
	RunE: func(cmd *cobra.Command, args []string) error {
		if migrator == nil {
			return errors.New("migrator not initialized")
		}
		return migrator.Down()
	},
}

var migrateStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show the current migration version",
	RunE: func(cmd *cobra.Command, args []string) error {
		if migrator == nil {
			return errors.New("migrator not initialized")
		}
		version, dirty, err := migrator.Version()
		if err != nil {
			return err
		}
		fmt.Printf("Version: %d, Dirty: %v\n", version, dirty)
		return nil
	},
}

var migrateCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new migration file",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if migrator == nil {
			return errors.New("migrator not initialized")
		}
		return migrator.Create(args[0])
	},
}

var migrateForceCmd = &cobra.Command{
	Use:   "force",
	Short: "Force the migration version",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if migrator == nil {
			return errors.New("migrator not initialized")
		}
		var version int
		if _, err := fmt.Sscanf(args[0], "%d", &version); err != nil {
			return fmt.Errorf("invalid version: %w", err)
		}
		return migrator.Force(version)
	},
}

func initConfigAndMigrator() error {
	bindenvs(cfg)
	viper.SetDefault("dbdriver", string(migrations.DialectPostgres))
	viper.SetDefault("dbmaxopenconns", config.DefaultDBMaxOpenConns)
	if err := viper.Unmarshal(&cfg.PassConfig); err != nil {
		return fmt.Errorf("failed to unmarshal config: %w", err)
	}

	db, err := openDatabase(cfg.PassConfig)
	if err != nil {
		return err
	}

	m, err := NewMigrator(db)
	if err != nil {
		return fmt.Errorf("error initializing migrator: %w", err)
	}
	migrator = m
	return nil
}

// openDatabase opens a Postgres connection using the configured credentials.
// PASSWORDEXCHANGE_DBDRIVER is kept for compatibility with existing Secrets:
// empty or "postgres" is accepted, anything else is rejected.
func openDatabase(c config.PassConfig) (*sql.DB, error) {
	switch migrations.Dialect(c.DbDriver) {
	case "", migrations.DialectPostgres:
	default:
		return nil, fmt.Errorf("unsupported PASSWORDEXCHANGE_DBDRIVER %q (expected \"postgres\")", c.DbDriver)
	}
	if err := dsn.ValidateSSLMode(c.DbSSLMode); err != nil {
		return nil, err
	}
	db, err := sql.Open("pgx", dsn.PostgresURL(c.DbHost, c.DbPort, c.DbUser, c.DbPass, c.DbName, c.DbSSLMode))
	if err != nil {
		return nil, fmt.Errorf("error opening database: %w", err)
	}
	return db, nil
}

// this is required due to viper not automatically mapping env to marshal https://github.com/spf13/viper/issues/584
func bindenvs(iface interface{}, parts ...string) {
	ifv := reflect.ValueOf(iface)
	if ifv.Kind() == reflect.Ptr {
		ifv = ifv.Elem()
	}
	for i := 0; i < ifv.NumField(); i++ {
		v := ifv.Field(i)
		t := ifv.Type().Field(i)
		tv, ok := t.Tag.Lookup("mapstructure")
		if !ok {
			continue
		}
		if tv == ",squash" {
			bindenvs(v.Interface(), parts...)
			continue
		}
		switch v.Kind() {
		case reflect.Struct:
			bindenvs(v.Interface(), append(parts, tv)...)
		default:
			viper.BindEnv(strings.Join(append(parts, tv), "."))
		}
	}
}

func init() {
	// Setup command hierarchy
	databaseCmd.AddCommand(migrateCmd)
	migrateCmd.AddCommand(migrateUpCmd)
	migrateCmd.AddCommand(migrateDownCmd)
	migrateCmd.AddCommand(migrateStatusCmd)
	migrateCmd.AddCommand(migrateCreateCmd)
	migrateCmd.AddCommand(migrateForceCmd)

	// Register with root command
	cmd.RootCmd.AddCommand(databaseCmd)
}
