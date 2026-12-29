// Package tcp answers one request after the other on each connection.
package tcp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/Scrollout/scrollout-f2/smtp-access/internal/platform"
)

const (
	// Postfix keeps a connection open for 300 s without a request, and closes it itself.
	idleTime  = 10 * time.Minute
	writeTime = 5 * time.Second
)

// MaxRequest is the largest request of Postfix that this service accepts.
const MaxRequest = 64 << 10

// Answer reads one request and gives its answer. After an error, the connection closes and Postfix uses its safe answer.
// io.EOF means that the caller has no more requests.
type Answer func(ctx context.Context, request *bufio.Reader) ([]byte, error)

// Server listens on one port.
type Server struct {
	logger   *slog.Logger
	listener net.Listener
	answer   Answer
}

// Listen opens the port, so a used port is a fault at the start.
func Listen(ctx context.Context, logger *slog.Logger, address string, answer Answer) (*Server, error) {
	var config net.ListenConfig
	listener, err := config.Listen(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("open port: %w", err)
	}
	return &Server{logger, listener, answer}, nil
}

// Address gives the open port.
func (s *Server) Address() string { return s.listener.Addr().String() }

// Run answers until the context ends. Then it closes all connections.
func (s *Server) Run(ctx context.Context) error {
	var open sync.WaitGroup
	defer open.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	_ = context.AfterFunc(ctx, func() { _ = s.listener.Close() })
	for {
		connection, err := s.listener.Accept()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			// E.g. too many open files. The next connection can work.
			s.logger.ErrorContext(ctx, "accept a connection", slog.Any("error", err))
			if err = platform.Wait(ctx, 100*time.Millisecond); err != nil {
				return err
			}
			continue
		}
		open.Go(func() { s.serve(ctx, connection) })
	}
}

func (s *Server) serve(ctx context.Context, connection net.Conn) {
	stop := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer func() {
		_ = stop()
		_ = connection.Close()
	}()
	reader := bufio.NewReaderSize(connection, 4<<10)
	caller := platform.HostOf(connection.RemoteAddr().String())
	for {
		request := platform.WithSender(platform.WithTrace(ctx, platform.NewTrace()), caller)
		err := s.next(request, connection, reader)
		if errors.Is(err, io.EOF) || ctx.Err() != nil {
			return
		}
		if err != nil {
			s.logger.WarnContext(request, "the connection closes", slog.String("port", s.Address()), slog.Any("error", err))
			return
		}
	}
}

func (s *Server) next(ctx context.Context, connection net.Conn, reader *bufio.Reader) (err error) {
	defer func() {
		if fault := recover(); fault != nil {
			err = fmt.Errorf("internal error: %v", fault)
		}
	}()
	if err = connection.SetReadDeadline(time.Now().Add(idleTime)); err != nil {
		return err
	}
	content, err := s.answer(ctx, reader)
	if err != nil {
		return err
	}
	if err = connection.SetWriteDeadline(time.Now().Add(writeTime)); err != nil {
		return err
	}
	_, err = connection.Write(content)
	return err
}
