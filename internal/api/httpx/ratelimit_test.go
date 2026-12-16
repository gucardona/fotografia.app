package httpx_test

import (
	"fmt"
	"testing"
	"time"

	"fotografia/internal/api/httpx"
)

func TestRateLimiter(t *testing.T) {
	l := httpx.NewRateLimiter(3, 50*time.Millisecond)
	for i := 0; i < 3; i++ {
		if !l.Allow("a") {
			t.Fatalf("attempt %d should pass", i+1)
		}
	}
	if l.Allow("a") {
		t.Fatal("the 4th attempt inside the window should be blocked")
	}
	if !l.Allow("b") {
		t.Fatal("another key is not affected")
	}
	time.Sleep(70 * time.Millisecond)
	if !l.Allow("a") {
		t.Fatal("after the window the key passes again")
	}
}

func TestRateLimiterForgetsKeysThatWentQuiet(t *testing.T) {
	l := httpx.NewRateLimiter(3, 30*time.Millisecond)
	for i := range 200 {
		l.Allow(fmt.Sprint("ip", i))
	}
	if l.Keys() != 200 {
		t.Fatalf("keys = %d", l.Keys())
	}
	time.Sleep(50 * time.Millisecond)
	l.Allow("late")
	if l.Keys() != 1 {
		t.Errorf("keys = %d after the window, want only the one that just came", l.Keys())
	}
}
