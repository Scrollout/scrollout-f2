// Package logfilter runs a program and removes the time from the start of each line of its log.
// Kubernetes writes a time in the format of RFC 3339 before each line.
package logfilter

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"syscall"

	"github.com/Scrollout/scrollout-f2-shared/assert"
)

// TimeRemover gives a function that removes the time from the start of a line. It keeps each other line as it is.
func TimeRemover() func(line []byte) []byte {
	// The header of the Kubernetes library klog, e.g. "I1228 12:51:13.666198       1 api.go:106] ". Its first letter is the severity.
	klogTime := regexp.MustCompile(`^([IWEF])\d{4} \d{2}:\d{2}:\d{2}\.\d{6} +`)
	// The header of the package log of Go, e.g. "2026/12/28 12:09:32 ".
	goTime := regexp.MustCompile(`^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2}(?:\.\d+)? `)
	return func(line []byte) []byte {
		if klogTime.Match(line) {
			return klogTime.ReplaceAll(line, []byte("$1 "))
		}
		return goTime.ReplaceAll(line, nil)
	}
}

// Run starts a program, passes on each signal, and returns its exit code after the end of its log.
// The channel can be nil. Then the program gets no signal.
// As in a shell, the exit code of a program that a signal ended is 128 plus the number of the signal.
func Run(program string, args []string, stdout, stderr io.Writer, signals <-chan os.Signal) (int, error) {
	if err := errors.Join(
		assert.Parameter("program", program != "", "set LOG_FILTER_PROGRAM"),
		assert.Parameter("stdout", stdout != nil, "nil is not a value for it"),
		assert.Parameter("stderr", stderr != nil, "nil is not a value for it"),
	); err != nil {
		return 0, err
	}
	// The image names the program, and the pod gives its arguments.
	cmd := exec.Command(program, args...) //nolint:gosec,noctx // G204: to run this program is the purpose. It ends with its signals, not with a context.
	fromStdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, fmt.Errorf("open the output of %s: %w", program, err)
	}
	fromStderr, err := cmd.StderrPipe()
	if err != nil {
		return 0, fmt.Errorf("open the error output of %s: %w", program, err)
	}
	if err = cmd.Start(); err != nil {
		return 0, fmt.Errorf("start %s: %w", program, err)
	}

	ended := make(chan struct{})
	defer close(ended)
	go passOn(signals, cmd.Process, ended)

	var stdoutErr, stderrErr error
	var copies sync.WaitGroup
	copies.Go(func() { stdoutErr = copyLines(stdout, fromStdout) })
	copies.Go(func() { stderrErr = copyLines(stderr, fromStderr) })
	copies.Wait()

	err = cmd.Wait()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, fmt.Errorf("wait for %s: %w", program, err)
	}
	if err = errors.Join(stdoutErr, stderrErr); err != nil {
		return 0, fmt.Errorf("copy the log of %s: %w", program, err)
	}
	if status, ok := cmd.ProcessState.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal()), nil
	}
	return cmd.ProcessState.ExitCode(), nil
}

func passOn(signals <-chan os.Signal, process *os.Process, ended <-chan struct{}) {
	for {
		select {
		case signal, isOpen := <-signals:
			if !isOpen {
				signals = nil
				continue
			}
			// The program can end at the same moment. Then nobody needs the signal.
			_ = process.Signal(signal)
		case <-ended:
			return
		}
	}
}

// copyLines passes on each line as soon as it is complete. Of a long line, it keeps only a part in memory.
// After a failed write, it reads on: otherwise, the program would wait for ever.
func copyLines(to io.Writer, from io.Reader) error {
	var failed error
	withoutTime := TimeRemover()
	lines := bufio.NewReaderSize(from, 64*1024)
	for start := true; ; {
		part, err := lines.ReadSlice('\n')
		if start {
			part = withoutTime(part)
		}
		if failed == nil {
			_, failed = to.Write(part)
		}
		start = !errors.Is(err, bufio.ErrBufferFull)
		if err != nil && start {
			if errors.Is(err, io.EOF) {
				return failed
			}
			return errors.Join(failed, err)
		}
	}
}
