// Command admin-ui is the web page for administrators. It uses only the settings API.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2/admin-ui/internal/platform"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "admin-ui:", err)
		os.Exit(1)
	}
}

func run() error {
	config := platform.NewConfig(os.LookupEnv)
	level := config.LogLevel()
	if err := config.Err(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	logger := platform.NewLogger(os.Stdout, "admin-ui", level)
	return platform.NewService(logger, platform.HealthAddress).Run(ctx)
}
