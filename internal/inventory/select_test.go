package inventory

import (
	"strings"
	"testing"
)

func TestSelect(t *testing.T) {
	inv := example(t)
	for expr, want := range map[string]string{
		"group:web":                                   "web-01 web-02",
		"group:nope":                                  "",
		"host:web-0*":                                 "web-01 web-02",
		"host:db-01":                                  "db-01",
		"host:*":                                      "web-01 web-02 db-01",
		`var:env == "prod"`:                           "web-01 web-02 db-01",
		`var:env != "prod"`:                           "",
		`var:http_port == 8080`:                       "web-02",
		`var:http_port == 80.0`:                       "web-01",
		`var:http_port in [80, 443]`:                  "web-01",
		`var:pg_role exists`:                          "db-01",
		`var:drain == true`:                           "web-01",
		`var:drain != true`:                           "web-02 db-01",
		`not var:drain == true`:                       "web-02 db-01",
		"group:web and not group:canary":              "web-02",
		"group:db or group:canary":                    "web-01 db-01",
		"group:web and (host:*-01 or group:db)":       "web-01",
		"(group:web)":                                 "web-01 web-02",
		`group:web and var:env == "prod" or group:db`: "web-01 web-02 db-01",
		"not not group:db":                            "db-01",
		`var:env in ["staging", "prod"]`:              "web-01 web-02 db-01",
		`var:env in []`:                               "",
		`var:pg_role == 'primary'`:                    "db-01",
	} {
		got, err := inv.Select(expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if names(got) != want {
			t.Errorf("%s: got %q, want %q", expr, names(got), want)
		}
	}
}

// and binds tighter than or
func TestPrecedence(t *testing.T) {
	inv := example(t)
	a, _ := inv.Select("group:db or group:web and group:canary")
	b, _ := inv.Select("group:db or (group:web and group:canary)")
	if names(a) != names(b) || names(a) != "web-01 db-01" {
		t.Errorf("%s / %s", names(a), names(b))
	}
}

func TestSelectErrors(t *testing.T) {
	inv := example(t)
	for expr, want := range map[string]string{
		"":                       "empty",
		"group:":                 "name",
		"web":                    "group:, host: or var:",
		"group:web and":          "end",
		"group:web group:db":     "after",
		"(group:web":             ")",
		"group:web)":             "after",
		"var:env":                "==, !=, in or exists",
		`var:env == `:            "value",
		`var:env == "unclosed`:   "unterminated",
		`var:env in "x"`:         "[",
		`var:env in ["a" "b"]`:   ", or ]",
		"var:1x exists":          "name",
		"host:[":                 "pattern",
		`var:env == prod`:        "value",
		"group:web && group:db":  "unexpected",
		strings.Repeat("(", 200): "deep",
		strings.Repeat("not ", 200) + "group:web": "deep",
	} {
		_, err := inv.Select(expr)
		if err == nil {
			t.Errorf("%q: accepted", expr)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v (want %q)", expr, err, want)
		}
	}
}

// errors give the position of the problem
func TestErrorPosition(t *testing.T) {
	_, err := Parse("group:web and var:env ==")
	if err == nil || !strings.Contains(err.Error(), "column 25") {
		t.Errorf("%v", err)
	}
}

func TestString(t *testing.T) {
	for _, expr := range []string{"group:web", `var:env == "prod"`, "not (group:a or group:b) and host:x*", `var:p in [1, "a", true]`} {
		e, err := Parse(expr)
		if err != nil {
			t.Fatal(err)
		}
		again, err := Parse(e.String())
		if err != nil || again.String() != e.String() {
			t.Errorf("%q -> %q -> %v", expr, e.String(), err)
		}
	}
}

// FuzzParse: no input panics, and what parses prints to an equal expression
func FuzzParse(f *testing.F) {
	for _, s := range []string{"group:web", `var:env == "prod" and not host:x*`, "(a", `var:x in [1, 2.5, "s", false]`, `var:x exists or group:y`} {
		f.Add(s)
	}
	inv := func() *Inventory {
		b := NewBuilder()
		_ = b.AddGroup("web", map[string]any{"env": "prod"}, Access{})
		_ = b.AddHost(Spec{Name: "web-01", Groups: []string{"web"}, Vars: map[string]any{"x": 1}})
		i, _ := b.Build()
		return i
	}()
	f.Fuzz(func(t *testing.T, s string) {
		e, err := Parse(s)
		if err != nil {
			return
		}
		again, err := Parse(e.String())
		if err != nil || again.String() != e.String() {
			t.Fatalf("%q prints as %q, which gives %v", s, e.String(), err)
		}
		_, _ = inv.Select(s)
	})
}
