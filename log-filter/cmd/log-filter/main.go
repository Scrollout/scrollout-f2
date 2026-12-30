// Command log-filter runs the program in LOG_FILTER_PROGRAM with its own arguments.
// It removes the time from the start of each line that the program writes.
package main

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/Scrollout/scrollout-f2-gateway/log-filter/internal/logfilter"
	"github.com/Scrollout/scrollout-f2-shared/assert"
)

func main() {
	signals := make(chan os.Signal, 8)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	os.Exit(start(os.Getenv("LOG_FILTER_PROGRAM"), os.Args[1:], os.Stdout, os.Stderr, signals))
}

// start gives the exit code.
func start(program string, arguments []string, output, errorOutput io.Writer, signals <-chan os.Signal) int {
	assert.Require(assert.Present("errorOutput", errorOutput))
	code, err := logfilter.Run(program, arguments, output, errorOutput, signals)
	if err != nil {
		_, _ = fmt.Fprintln(errorOutput, "log-filter:", err)
		// As in a shell: the program did not run.
		return 127
	}
	return code
}
