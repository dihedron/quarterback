package std

import (
	"net/http"
	"strings"
	"testing"

	"github.com/dihedron/sidereal/pkg/sdk"
)

func TestCheckRedirect(t *testing.T) {
	req := func(raw string) *http.Request {
		r, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Authorization", "Bearer tok")
		return r
	}
	check := checkRedirect(map[string]sdk.Secret{"Authorization": sdk.Secret("Bearer tok")})

	// https -> http downgrade must be refused
	if err := check(req("http://example.com/a"), []*http.Request{req("https://example.com/")}); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("https -> http: %v", err)
	}
	// same-origin https keeps secret headers
	same := req("https://example.com/b")
	if err := check(same, []*http.Request{req("https://example.com/a")}); err != nil || same.Header.Get("Authorization") == "" {
		t.Errorf("same origin: %v, header %q", err, same.Header.Get("Authorization"))
	}
	// cross-origin https strips secret headers
	other := req("https://other.example/b")
	if err := check(other, []*http.Request{req("https://example.com/a")}); err != nil || other.Header.Get("Authorization") != "" {
		t.Errorf("cross origin: %v, header %q", err, other.Header.Get("Authorization"))
	}
	// too many redirects
	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = req("https://example.com/")
	}
	if err := check(req("https://example.com/"), via); err == nil {
		t.Error("expected error on 10 redirects")
	}
}
