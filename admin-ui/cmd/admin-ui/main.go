// Command admin-ui is the web page for administrators. It uses only the settings API.
//
//	admin-ui          answers the browser
//	admin-ui migrate  changes the tables of the sessions to the newest version, then ends
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/platform"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "admin-ui:", err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	isMigration := slices.Equal(arguments, []string{"migrate"})
	if len(arguments) > 0 && !isMigration {
		return errors.New("usage: admin-ui [migrate]")
	}
	config := platform.NewConfig(os.LookupEnv)
	level := config.LogLevel()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	if isMigration {
		if err := config.Err(); err != nil {
			return err
		}
		return migrate(ctx, platform.NewLogger(os.Stdout, "admin-ui-migrate", level))
	}
	return serve(ctx, config, platform.NewLogger(os.Stdout, "admin-ui", level))
}
