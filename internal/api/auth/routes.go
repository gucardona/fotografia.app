// Package auth serves the login, the session and the signed-in user. There is no sign-up: the one admin is created outside the app.
package auth

import (
	"net/http"

	"fotografia/internal/api/httpx"
)

// Handler serves the auth routes. It holds the login rate limiter.
type Handler struct {
	*httpx.Env
	limiter *httpx.RateLimiter
}

// New returns a Handler sharing env, with the rate limiter for logins set.
func New(env *httpx.Env, limiter *httpx.RateLimiter) *Handler {
	return &Handler{Env: env, limiter: limiter}
}

// Routes registers the session routes on mux. public serves the routes that need no session and admin wraps the others.
func (s *Handler) Routes(mux *http.ServeMux, public, admin func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/session", public(s.login))
	mux.Handle("DELETE /api/session", admin(s.logout))
	mux.Handle("GET /api/me", admin(s.me))
}
