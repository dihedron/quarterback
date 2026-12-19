package inventory

import (
	"strings"
	"testing"
)

// the example inventory of spec §5
func example(t *testing.T) *Inventory {
	t.Helper()
	b := NewBuilder()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(b.AddGroup("web", map[string]any{"env": "prod", "http_port": 80}))
	must(b.AddGroup("db", map[string]any{"env": "prod"}))
	must(b.AddGroup("canary", map[string]any{"env": "prod", "drain": true}))
	must(b.AddHost(Spec{Name: "web-01", Address: "10.0.1.11", User: "qb", Groups: []string{"web", "canary"}}))
	must(b.AddHost(Spec{Name: "web-02", Address: "10.0.1.12", User: "qb", Groups: []string{"web"}, Vars: map[string]any{"http_port": 8080}}))
	must(b.AddHost(Spec{Name: "db-01", Address: "10.0.2.21", User: "qb", Port: 2222, Groups: []string{"db"}, Vars: map[string]any{"pg_role": "primary"}}))
	inv, err := b.Build()
	must(err)
	return inv
}

func TestBuild(t *testing.T) {
	inv := example(t)
	if names(inv.All()) != "web-01 web-02 db-01" {
		t.Errorf("order: %s", names(inv.All()))
	}
	web02 := inv.Host("web-02")
	if web02 == nil || web02.Vars["http_port"] != int64(8080) || web02.Vars["env"] != "prod" {
		t.Fatalf("%+v", web02)
	}
	if web02.Origin("http_port") != "host web-02" || web02.Origin("env") != "group web" || web02.Origin("nope") != "" {
		t.Errorf("origins %q %q", web02.Origin("http_port"), web02.Origin("env"))
	}
	if inv.Host("db-01").Port != 2222 || inv.Host("web-01").Port != DefaultPort {
		t.Error("ports")
	}
	if inv.Host("nope") != nil {
		t.Error("a missing host was found")
	}
	if names(inv.Group("web")) != "web-01 web-02" || inv.Group("nope").Len() != 0 {
		t.Errorf("group web: %s", names(inv.Group("web")))
	}
	if g := inv.Groups(); strings.Join(g, " ") != "web db canary" {
		t.Errorf("groups %v", g)
	}
	if h := inv.Host("web-01"); strings.Join(h.Groups, " ") != "web canary" || h.Vars["drain"] != true {
		t.Errorf("%+v", h)
	}
}

// two groups of one host disagree on a key: the build fails naming both
func TestConflict(t *testing.T) {
	b := NewBuilder()
	_ = b.AddGroup("web", map[string]any{"env": "prod"})
	_ = b.AddGroup("staging", map[string]any{"env": "staging"})
	_ = b.AddHost(Spec{Name: "web-01", Groups: []string{"web", "staging"}})
	_, err := b.Build()
	if err == nil {
		t.Fatal("no conflict reported")
	}
	for _, want := range []string{"web-01", `"env"`, "web", "staging"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %s", err, want)
		}
	}
	// the same value in both groups is no conflict, and the host may override
	b = NewBuilder()
	_ = b.AddGroup("web", map[string]any{"env": "prod", "tags": []any{"a", "b"}})
	_ = b.AddGroup("canary", map[string]any{"env": "prod", "tags": []any{"a", "b"}})
	_ = b.AddGroup("other", map[string]any{"env": "staging"})
	_ = b.AddHost(Spec{Name: "web-01", Groups: []string{"web", "canary"}})
	_ = b.AddHost(Spec{Name: "web-02", Groups: []string{"web", "other"}, Vars: map[string]any{"env": "mixed"}})
	inv, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	if inv.Host("web-02").Vars["env"] != "mixed" || inv.Host("web-02").Origin("env") != "host web-02" {
		t.Errorf("%+v", inv.Host("web-02").Vars)
	}
}

// every conflict is reported, not only the first
func TestAllConflicts(t *testing.T) {
	b := NewBuilder()
	_ = b.AddGroup("a", map[string]any{"x": 1, "y": 1})
	_ = b.AddGroup("b", map[string]any{"x": 2, "y": 2})
	_ = b.AddHost(Spec{Name: "h1", Groups: []string{"a", "b"}})
	_ = b.AddHost(Spec{Name: "h2", Groups: []string{"a", "b"}})
	_, err := b.Build()
	if err == nil || strings.Count(err.Error(), "\n") != 3 {
		t.Errorf("%v", err)
	}
}

func TestInvalid(t *testing.T) {
	b := NewBuilder()
	for _, c := range []struct {
		name string
		err  error
	}{
		{"empty group", b.AddGroup("", nil)},
		{"bad group name", b.AddGroup("we b", nil)},
		{"bad var name", b.AddGroup("g", map[string]any{"bad-key": 1})},
		{"bad var type", b.AddGroup("g2", map[string]any{"f": func() {}})},
		{"bad nested type", b.AddGroup("g3", map[string]any{"m": map[string]any{"k": struct{}{}}})},
		{"empty host", b.AddHost(Spec{})},
		{"bad host name", b.AddHost(Spec{Name: "../x"})},
		{"bad port", b.AddHost(Spec{Name: "h", Port: 70000})},
		{"bad host var", b.AddHost(Spec{Name: "h2", Vars: map[string]any{"1x": 1}})},
	} {
		if c.err == nil {
			t.Errorf("%s: accepted", c.name)
		}
	}
	if err := b.AddGroup("ok", nil); err != nil {
		t.Fatal(err)
	}
	if err := b.AddGroup("ok", nil); err == nil {
		t.Error("a duplicate group was accepted")
	}
	if err := b.AddHost(Spec{Name: "h3"}); err != nil {
		t.Fatal(err)
	}
	if err := b.AddHost(Spec{Name: "h3"}); err == nil {
		t.Error("a duplicate host was accepted")
	}
	if err := b.AddHost(Spec{Name: "h4", Groups: []string{"ok", "ok"}}); err == nil {
		t.Error("a host in the same group twice was accepted")
	}
	if err := b.AddHost(Spec{Name: "h5", Groups: []string{"missing"}}); err != nil {
		t.Fatal(err) // groups may be declared after their hosts
	}
	if _, err := b.Build(); err == nil || !strings.Contains(err.Error(), `"missing"`) {
		t.Errorf("an unknown group: %v", err)
	}
}

// values are normalised and frozen: the caller's maps do not reach the inventory
func TestValues(t *testing.T) {
	vars := map[string]any{"n": 3, "f": 1.5, "u": uint8(7), "list": []string{"a"}, "m": map[string]any{"k": []any{1, "x"}}, "s": map[string]string{"a": "b"}}
	b := NewBuilder()
	_ = b.AddHost(Spec{Name: "h", Vars: vars})
	inv, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	vars["n"] = 4
	h := inv.Host("h")
	if h.Vars["n"] != int64(3) || h.Vars["u"] != int64(7) || h.Vars["f"] != 1.5 {
		t.Errorf("%#v", h.Vars)
	}
	if l, ok := h.Vars["list"].([]any); !ok || l[0] != "a" {
		t.Errorf("%#v", h.Vars["list"])
	}
	if m, ok := h.Vars["m"].(map[string]any); !ok || m["k"].([]any)[0] != int64(1) {
		t.Errorf("%#v", h.Vars["m"])
	}
	if m, ok := h.Vars["s"].(map[string]any); !ok || m["a"] != "b" {
		t.Errorf("%#v", h.Vars["s"])
	}
}

func TestLimit(t *testing.T) {
	inv := example(t)
	limited, err := inv.Limit("host:web-*")
	if err != nil {
		t.Fatal(err)
	}
	if names(limited.All()) != "web-01 web-02" || names(limited.Group("db")) != "" {
		t.Errorf("all %s, db %s", names(limited.All()), names(limited.Group("db")))
	}
	sel, err := limited.Select("var:env == \"prod\"")
	if err != nil || names(sel) != "web-01 web-02" {
		t.Errorf("%v %s", err, names(sel))
	}
	if limited.LimitExpr() != "host:web-*" || inv.LimitExpr() != "" {
		t.Error("LimitExpr")
	}
	// Host still finds hosts outside the limit: the limit restricts selections
	if limited.Host("db-01") == nil {
		t.Error("Host is limited")
	}
	twice, _ := limited.Limit("group:canary")
	if names(twice.All()) != "web-01" {
		t.Errorf("limits do not compose: %s", names(twice.All()))
	}
	if _, err := inv.Limit("group:"); err == nil {
		t.Error("a bad limit was accepted")
	}
}

func names(s HostSet) string {
	var n []string
	for _, h := range s.Hosts() {
		n = append(n, h.Name)
	}
	return strings.Join(n, " ")
}
