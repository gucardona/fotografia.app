package httpx_test

import (
	"errors"
	"net/http/httptest"
	"testing"

	"fotografia/internal/api/httpx"
)

func TestValidDate(t *testing.T) {
	for _, ok := range []string{"2026-10-09", "2028-02-29"} {
		if !httpx.ValidDate(ok) {
			t.Errorf("%q should be valid", ok)
		}
	}
	for _, bad := range []string{"", "2026-02-30", "2027-02-29", "09/10/2026", "2026-10-9", "hoje"} {
		if httpx.ValidDate(bad) {
			t.Errorf("%q should be invalid", bad)
		}
	}
}

func TestFieldErrors(t *testing.T) {
	fe := httpx.FieldErrors{}
	if fe.Err() != nil {
		t.Fatal("with no errors, err() is nil")
	}
	fe.Add("name", "first")
	fe.Add("name", "second") // the first error of each field wins
	fe.Add("date", "invalid")
	var ae *httpx.APIError
	if !errors.As(fe.Err(), &ae) || ae.Status != 400 || ae.Code != "validation" {
		t.Fatalf("err() = %v", fe.Err())
	}
	if ae.Fields["name"] != "first" || ae.Fields["date"] != "invalid" || len(ae.Fields) != 2 {
		t.Errorf("fields: %+v", ae.Fields)
	}
	if ae.Error() == "" || !httpx.AsAPIError(ae, &ae) {
		t.Error("apiError must implement error and be recognizable by errors.As")
	}
}

func TestPathID(t *testing.T) {
	for value, want := range map[string]int64{"1": 1, "42": 42} {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", value)
		if got, err := httpx.PathID(r, "id"); err != nil || got != want {
			t.Errorf("pathID(%q) = %d, %v", value, got, err)
		}
	}
	for _, bad := range []string{"", "0", "-3", "abc", "1.5"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("id", bad)
		if _, err := httpx.PathID(r, "id"); err == nil {
			t.Errorf("pathID(%q) should fail with 404", bad)
		}
	}
}

func TestRedactPathHidesTheVisitorToken(t *testing.T) {
	for in, want := range map[string]string{
		"/api/s/abc123":                      "/api/s/:token",
		"/api/s/abc123/assets/4/thumb/small": "/api/s/:token/assets/4/thumb/small",
		"/s/abc123":                          "/s/:token",
		"/s/abc123/x":                        "/s/:token/x",
		"/api/folders/3":                     "/api/folders/3",
		"/api/shares":                        "/api/shares",
		"/assets/index.js":                   "/assets/index.js",
	} {
		if got := httpx.RedactPath(in); got != want {
			t.Errorf("RedactPath(%q) = %q, want %q", in, got, want)
		}
	}
}
