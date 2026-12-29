// Command admin-ui is the web page for administrators. It uses only the settings API.
//
//	admin-ui          answers the browser
//	admin-ui migrate  changes the tables of the sessions to the newest version, then ends
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2-shared/platform"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
	"github.com/Scrollout/scrollout-f2/admin-ui/db"
)

func main() {
	service, err := readService(os.Args[1:])
	if err != nil {
		// A person reads this, not a program.
		_, _ = fmt.Fprintln(os.Stderr, "admin-ui:", err)
		os.Exit(1)
	}
	config := platform.NewConfig(os.LookupEnv)
	logger := platform.NewLogger(os.Stdout, service, config.LogLevel())
	if err := run(service, config, logger); err != nil {
		logger.Error("the service ends with an error", slog.Any("error", err))
		os.Exit(1)
	}
}

// The names of the two services in the log.
const (
	pagesService     = "admin-ui"
	migrationService = "admin-ui-migrate"
)

func readService(arguments []string) (string, error) {
	switch {
	case len(arguments) == 0:
		return pagesService, nil
	case len(arguments) == 1 && arguments[0] == "migrate":
		return migrationService, nil
	default:
		return "", errors.New("usage: admin-ui [migrate]")
	}
}

func run(service string, config *platform.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	if service == migrationService {
		if err := config.Err(); err != nil {
			return err
		}
		return postgres.Migrate(ctx, logger, "", db.Files())
	}
	return serve(ctx, config, logger)
}
