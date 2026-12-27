package platform

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// NewLogger writes one JSON object for each line. A line break in a value stays inside its string,
// so no value can add a false log entry.
func NewLogger(out io.Writer, service string, level slog.Level) *slog.Logger {
	handler := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level})
	return slog.New(contextHandler{handler}).With(slog.String("service", service))
}

// contextHandler adds what the context knows: the trace ID to each log line, and the sender of the request to each fault.
type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(ctx context.Context, record slog.Record) error {
	addSender(ctx, &record)
	if trace, found := TraceFrom(ctx); found {
		record.AddAttrs(slog.String("traceId", trace.TraceID()))
	}
	return h.Handler.Handle(ctx, record)
}

func (h contextHandler) WithAttrs(attributes []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attributes)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}

// Observe takes over the trace context of a request, or starts a new trace. It notes the sender, and logs each answer.
// The log has no query and no header, because both can hold a secret.
func Observe(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		r = r.WithContext(WithSender(WithTrace(r.Context(), TraceFromHeader(r.Header)), HostOf(r.RemoteAddr)))
		answer := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(answer, r)
		logger.LogAttrs(r.Context(), slog.LevelInfo, "request answered",
			slog.String("method", r.Method),
			slog.String("route", r.Pattern),
			slog.Int("status", answer.status),
			slog.Int64("durationMs", time.Since(start).Milliseconds()),
		)
	})
}

// statusWriter remembers the status code for the log.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Unwrap gives http.ResponseController the original writer.
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
