// Package db holds the SQL files of config-api.
package db

import (
	"embed"
	"io/fs"

	"github.com/Scrollout/scrollout-f2-shared/assert"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Files are the migrations of goose.
func Files() fs.FS {
	files, err := fs.Sub(migrations, "migrations")
	// The name of the folder is fixed, so it is always valid.
	assert.Require(err)
	return files
}
