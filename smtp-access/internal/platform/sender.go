package platform

import (
	"context"
	"log/slog"
	"net"
)

// sender is who sent a request: a mail server or another program.
type sender struct {
	address string
}

type senderKey struct{}

// WithSender says who sent the request. The log uses it for each warning and error.
func WithSender(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, senderKey{}, sender{address: address})
}

// HostOf leaves out the port of an address.
func HostOf(address string) string {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return address
	}
	return host
}

// addSender says in a warning or an error who sent the request. It keeps a value that the entry has already.
func addSender(ctx context.Context, record *slog.Record) {
	known, found := ctx.Value(senderKey{}).(sender)
	if !found || record.Level < slog.LevelWarn {
		return
	}
	add := map[string]string{"sourceAddress": known.address}
	record.Attrs(func(attribute slog.Attr) bool {
		delete(add, attribute.Key)
		return true
	})
	for _, key := range []string{"sourceAddress"} {
		if add[key] != "" {
			record.AddAttrs(slog.String(key, add[key]))
		}
	}
}
