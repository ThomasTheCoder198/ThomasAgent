// Package actor carries who performs the current request, so audit rows name a person instead of a fixed constant.
package actor

import "context"

type key struct{}

// UserPrefix starts the audit actor of a signed-in user ("user:<uuid>"); system jobs keep their own constants.
const UserPrefix = "user:"

// WithActor returns ctx carrying the audit actor of the request.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, key{}, actor)
}

// FromContext returns the actor RequireSession set; ok is false for system work, which has no signed-in user.
func FromContext(ctx context.Context) (string, bool) {
	actor, ok := ctx.Value(key{}).(string)
	return actor, ok && actor != ""
}
