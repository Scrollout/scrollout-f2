// Package db holds the SQL files of admin-ui.
package db

import "embed"

// Migrations are the files of goose.
//
//go:embed migrations/*.sql
var Migrations embed.FS
