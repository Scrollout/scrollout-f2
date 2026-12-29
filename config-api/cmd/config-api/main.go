// Command config-api is the settings API. It has one process type for each task:
//
//	config-api read     answers all reads, and gives the published revisions to the mail servers
//	config-api write    checks and stores changes
//	config-api worker   publishes revisions and stores the result of each change
//	config-api migrate  changes the tables to the newest version, then ends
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
	"github.com/Scrollout/scrollout-f2/config-api/db"
)

func main() {
	process, err := readProcess(os.Args[1:])
	if err != nil {
		// A person reads this. Without a process type, the log has no name for the service.
		_, _ = fmt.Fprintln(os.Stderr, "config-api:", err)
		os.Exit(1)
	}
	config := platform.NewConfig(os.LookupEnv)
	logger := platform.NewLogger(os.Stdout, "config-"+process, config.LogLevel())
	if err := run(process, config, logger); err != nil {
		logger.Error("the service ends with an error", slog.Any("error", err))
		os.Exit(1)
	}
}

func readProcess(arguments []string) (string, error) {
	if len(arguments) != 1 {
		return "", errors.New("usage: config-api read | write | worker | migrate")
	}
	switch process := arguments[0]; process {
	case "read", "write", "worker", "migrate":
		return process, nil
	default:
		return "", fmt.Errorf("unknown process type %q: use read, write, worker or migrate", process)
	}
}

func run(process string, config *platform.Config, logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	if process == "migrate" {
		if err := config.Err(); err != nil {
			return err
		}
		return postgres.Migrate(ctx, logger, "", db.Files())
	}
	return serve(ctx, process, config, logger)
}
