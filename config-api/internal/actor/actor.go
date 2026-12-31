// Package actor says who sent a request.
package actor

import (
	"context"
)

// Actor is the person who made a request. Issuer and subject identify the person, the name is only for display.
type Actor struct {
	Issuer  string
	Subject string
	Name    string
}

type contextKey struct{}

// With gives a context that has the actor.
func With(ctx context.Context, who Actor) context.Context {
	return context.WithValue(ctx, contextKey{}, who)
}

// From gives the actor of the context. Without one, all its texts are empty.
func From(ctx context.Context) Actor {
	found, _ := ctx.Value(contextKey{}).(Actor)
	return found
}
