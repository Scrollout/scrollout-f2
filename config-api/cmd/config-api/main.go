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
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2/config-api/internal/platform"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "config-api:", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) != 1 {
		return errors.New("usage: config-api read | write | worker | migrate")
	}
	process := arguments[0]
	switch process {
	case "read", "write", "worker", "migrate":
	default:
		return fmt.Errorf("unknown process type %q: use read, write, worker or migrate", process)
	}

	config := platform.NewConfig(os.LookupEnv)
	level := config.LogLevel()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	logger := platform.NewLogger(os.Stdout, "config-"+process, level)

	if process == "migrate" {
		if err := config.Err(); err != nil {
			return err
		}
		return migrate(ctx, logger)
	}
	return serve(ctx, process, config, logger)
}
