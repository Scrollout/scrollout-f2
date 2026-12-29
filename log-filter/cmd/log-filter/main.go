// Command log-filter runs the program in LOG_FILTER_PROGRAM with its own arguments.
// It removes the time from the start of each line that the program writes.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2/log-filter/internal/logfilter"
)

func main() {
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	code, err := logfilter.Run(os.Getenv("LOG_FILTER_PROGRAM"), os.Args[1:], os.Stdout, os.Stderr, signals)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "log-filter:", err)
		// As in a shell: the program did not run.
		os.Exit(127)
	}
	os.Exit(code)
}
