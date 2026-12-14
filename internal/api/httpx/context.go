package httpx

import "context"

// ctxKey keys the values the middleware stores in a request context.
type ctxKey int

// ctxUserID keys the signed-in user's id.
const ctxUserID ctxKey = iota

// UserIDFrom returns the signed-in user's id, set by the user middleware.
func UserIDFrom(ctx context.Context) int64 { v, _ := ctx.Value(ctxUserID).(int64); return v }

// WithUser returns ctx carrying the signed-in user's id.
func WithUser(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, ctxUserID, id)
}
