// Command admin-ui is the web page for administrators. It uses only the settings API.
//
//	admin-ui          answers the browser
//	admin-ui migrate  changes the tables of the sessions to the newest version, then ends
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2-gateway/admin-ui/db"
	"github.com/Scrollout/scrollout-f2-shared/platform"
	"github.com/Scrollout/scrollout-f2-shared/postgres"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	code := program{os.LookupEnv, os.Stdout, os.Stderr}.start(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

// program has all that comes from outside. So a test can start the service in its own process.
type program struct {
	lookup              func(name string) (string, bool)
	output, errorOutput io.Writer
}

// start gives the exit code.
func (p program) start(ctx context.Context, arguments []string) int {
	service, err := readService(arguments)
	if err != nil {
		// A person reads this, not a program.
		_, _ = fmt.Fprintln(p.errorOutput, "admin-ui:", err)
		return 1
	}
	config := platform.NewConfig(p.lookup)
	logger := platform.NewLogger(p.output, service, config.LogLevel())
	if err := run(ctx, service, config, logger); err != nil {
		logger.Error("the service ends with an error", slog.Any("error", err))
		return 1
	}
	return 0
}

// The names of the two services in the log.
const (
	migrationService = "admin-ui-migrate"
)

func readService(arguments []string) (string, error) {
	const pagesService = "admin-ui"
	switch {
	case len(arguments) == 0:
		return pagesService, nil
	case len(arguments) == 1 && arguments[0] == "migrate":
		return migrationService, nil
	default:
		return "", errors.New("usage: admin-ui [migrate]")
	}
}

func run(ctx context.Context, service string, config *platform.Config, logger *slog.Logger) error {
	if service == migrationService {
		if err := config.Err(); err != nil {
			return err
		}
		return postgres.Migrate(ctx, logger, "", db.Files())
	}
	return serve(ctx, config, logger)
}
