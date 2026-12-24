// Package postgres provides a pgxpool-backed fx.Store and embedded goose migrations.
package postgres

import (
	"embed"

	"go.ralva.dev/lib/db/postgres/migrate"
)

const (
	// MigrationsDir is the directory inside Migrations holding the goose SQL files.
	MigrationsDir = "migrations"
	// TableName is the dedicated goose version table for go.ralva.dev/fx.
	TableName = "fx_goose_db_version"
)

// Migrations holds the forward-only goose SQL files under migrations/.
//
//go:embed migrations/*.sql
var Migrations embed.FS

// MigrationConfig returns the migrate.Config for applying the embedded fx schema.
func MigrationConfig() migrate.Config {
	return migrate.Config{
		FS:        Migrations,
		Dir:       MigrationsDir,
		TableName: TableName,
	}
}
