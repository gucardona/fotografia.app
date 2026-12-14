package auth

import "net/http"

// ClientIP exposes clientIP to the tests.
func ClientIP(r *http.Request) string { return clientIP(r) }
