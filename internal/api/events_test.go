package api_test

import (
	"testing"
	"time"

	"fotografia/internal/api/apitest"
)

const changedLine = `data: {"type":"changed"}`

// expectChanged waits for a change notice on the stream.
func expectChanged(t *testing.T, stream <-chan string, who string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case l := <-stream:
			if l == changedLine {
				return
			}
		case <-deadline:
			t.Fatalf("%s was not notified", who)
		}
	}
}

// expectQuiet fails if a change notice arrives on the stream within a short while.
func expectQuiet(t *testing.T, stream <-chan string, who string) {
	t.Helper()
	deadline := time.After(300 * time.Millisecond)
	for {
		select {
		case l := <-stream:
			if l == changedLine {
				t.Fatalf("%s should not have been notified", who)
			}
		case <-deadline:
			return
		}
	}
}

func TestSSEReachesTheSameUsersOtherTabs(t *testing.T) {
	app := apitest.New(t)
	ana := app.AddUser("Ana", "ana@example.com")
	tab1, tab2 := apitest.OpenStream(t, ana), apitest.OpenStream(t, ana)

	app.Server().NotifyUsers(ana.User.ID)
	expectChanged(t, tab1, "the tab that made the change")
	expectChanged(t, tab2, "Ana's other tab")
}

func TestSSEReachesOnlyTheNotifiedUser(t *testing.T) {
	app := apitest.New(t)
	ana := app.AddUser("Ana", "ana@example.com")
	bia := app.AddUser("Bia", "bia@example.com")
	anaStream, biaStream := apitest.OpenStream(t, ana), apitest.OpenStream(t, bia)

	app.Server().NotifyUsers(bia.User.ID)
	expectChanged(t, biaStream, "Bia")
	expectQuiet(t, anaStream, "Ana")
}

func TestSSENeedsASession(t *testing.T) {
	app := apitest.New(t)
	if status := app.Anon().Status("GET", "/api/events", nil); status != 401 {
		t.Fatalf("status %d, want 401", status)
	}
}
