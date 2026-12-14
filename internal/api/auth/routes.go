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

// Routes registers the session routes on mux. public serves the routes that need no session and user wraps the others.
func (s *Handler) Routes(mux *http.ServeMux, public, user func(httpx.HandlerFunc) http.Handler) {
	mux.Handle("POST /api/auth/login", public(s.login))
	mux.Handle("POST /api/auth/logout", user(s.logout))
	mux.Handle("GET /api/me", user(s.me))
}
