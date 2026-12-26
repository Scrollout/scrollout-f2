package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/Scrollout/scrollout-f2/config-api/db"
	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
)

const (
	connectTries = 30
	connectTime  = 5 * time.Second
)

// migrate changes the tables to the newest version. PostgreSQL can still be starting, so it waits for it.
// The connection comes from the standard variables of PostgreSQL, e.g. PGHOST.
func migrate(ctx context.Context, logger *slog.Logger) (err error) {
	config, err := pgx.ParseConfig("")
	if err != nil {
		return errors.New("the PostgreSQL settings are not correct")
	}
	database := stdlib.OpenDB(*config)
	defer func() { err = errors.Join(err, database.Close()) }()

	if err = waitForDatabase(ctx, logger, database.PingContext); err != nil {
		return err
	}
	files, err := fs.Sub(db.Migrations, "migrations")
	if err != nil {
		return fmt.Errorf("read the migrations: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, database, files)
	if err != nil {
		return fmt.Errorf("read the migrations: %w", err)
	}
	results, err := provider.Up(ctx)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	for _, result := range results {
		logger.InfoContext(ctx, "migration done", slog.String("file", result.Source.Path))
	}
	logger.InfoContext(ctx, "the tables have the newest version")
	return nil
}

func waitForDatabase(ctx context.Context, logger *slog.Logger, ping func(context.Context) error) error {
	backoff := platform.Backoff{First: time.Second, Max: 10 * time.Second}
	for try := 1; ; try++ {
		limited, cancel := context.WithTimeout(ctx, connectTime)
		err := ping(limited)
		cancel()
		if err == nil {
			return nil
		}
		if try == connectTries {
			return fmt.Errorf("PostgreSQL does not answer after %d tries: %w", try, err)
		}
		logger.WarnContext(ctx, "PostgreSQL does not answer yet", slog.Int("try", try), slog.Any("error", err))
		if err = platform.Wait(ctx, backoff.Next()); err != nil {
			return err
		}
	}
}
