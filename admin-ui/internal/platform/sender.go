package platform

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
)

// sender is who sent a request: a program or person.
type sender struct {
	address string
	account string
}

type senderKey struct{}

// WithSender says who sent the request. The log uses it for each warning and error.
func WithSender(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, senderKey{}, sender{address: address})
}

// WithAccount names the person whose request the context belongs to, by the subject of the identity provider.
func WithAccount(ctx context.Context, account string) context.Context {
	known, _ := ctx.Value(senderKey{}).(sender)
	known.account = account
	return context.WithValue(ctx, senderKey{}, known)
}

// SourceAddress is the last entry of X-Forwarded-For, because the admin proxy sets this header itself.
// Without the proxy, it is the address of the connection.
func SourceAddress(r *http.Request) string {
	forwarded := r.Header.Get("X-Forwarded-For")
	if last := strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:]); last != "" {
		return last
	}
	return hostOf(r.RemoteAddr)
}

// hostOf leaves out the port of an address.
func hostOf(address string) string {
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
	add := map[string]string{"sourceAddress": known.address, "account": known.account}
	record.Attrs(func(attribute slog.Attr) bool {
		delete(add, attribute.Key)
		return true
	})
	for _, key := range []string{"sourceAddress", "account"} {
		if add[key] != "" {
			record.AddAttrs(slog.String(key, add[key]))
		}
	}
}
