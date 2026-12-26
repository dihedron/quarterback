package lang

import (
	"strings"
	"testing"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
)

func TestUnknownPropagates(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "r1")
	u := r.unknown("lxd.instance(vm1).out.address")
	thr := &starlark.Thread{}
	thr.SetLocal(localRuntime, r)
	env := starlark.StringDict{"u": u, "is_known": starlark.NewBuiltin("is_known", builtinIsKnown)}
	for _, expr := range []string{
		`u.strip()`, `u["k"]`, `u + 1`, `1 + u`, `"https://" + u`, `"%s:8443" % u`,
		`"{}".format(u)`, `str(u)`, `[1, u]`, `{"a": u}`, `struct(a = u)`,
	} {
		env["struct"] = starlark.NewBuiltin("struct", starlarkstruct.Make)
		v, err := starlark.EvalOptions(fileOptions, thr, "t.star", expr, env)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if origins := r.unknownsIn(v); len(origins) != 1 || origins[0] != "lxd.instance(vm1).out.address" {
			t.Errorf("%s: origins %v of %s", expr, origins, v)
		}
		known, err := starlark.EvalOptions(fileOptions, thr, "t.star", "is_known(x)", starlark.StringDict{"x": v, "is_known": env["is_known"]})
		if err != nil || known != starlark.False {
			t.Errorf("is_known(%s) = %v, %v", expr, known, err)
		}
	}
	if origins := r.unknownsIn(starlark.String("plain")); len(origins) != 0 {
		t.Errorf("plain string: %v", origins)
	}
	if r.trapped() != "" {
		t.Errorf("propagation trapped: %s", r.trapped())
	}
}

func TestUnknownRefusesAndTraps(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "r1")
	u, w := r.unknown("a.b(h).out.x"), r.unknown("a.b(h).out.y")
	thr := &starlark.Thread{}
	env := starlark.StringDict{"u": u, "w": w}
	for expr, want := range map[string]string{
		`1 in u`: "a.b(h).out.x", `u == w`: "a.b(h).out.x", `u < w`: "a.b(h).out.x", `{u: 1}`: "unknown",
	} {
		if _, err := starlark.EvalOptions(fileOptions, thr, "t.star", expr, env); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an error naming %s", expr, err, want)
		}
	}
	for _, expr := range []string{`1 if u else 2`, `len(u)`, `[x for x in u]`} {
		r2 := newRuntime(nil, nil, 0, nil)
		r2.setMode("check", "r1")
		if _, err := starlark.EvalOptions(fileOptions, thr, "t.star", expr, starlark.StringDict{"u": r2.unknown("a.b(h).out.x")}); err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if got := r2.trapped(); got != "a.b(h).out.x" {
			t.Errorf("%s: trapped %q", expr, got)
		}
	}
}

func TestIsKnownInApply(t *testing.T) {
	v, _ := mustRun(t, runCase{files: courseFiles("def main(ctx):\n    return [is_known(1), is_known('x'), ctx.mode]\n")})
	if v.String() != `[True, True, "apply"]` {
		t.Fatalf("v = %s", v)
	}
}

func TestMarkers(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "r1")
	a, b := r.unknown("op.a"), r.unknown("op.b")
	s := "x" + a.String() + "y" + b.String() + a.String()
	if got := r.unknownsIn(starlark.String(s)); strings.Join(got, ",") != "op.a,op.b" {
		t.Fatalf("origins %v", got)
	}
	if got := r.describe(s); got != "x⟨unknown: op.a⟩y⟨unknown: op.b⟩⟨unknown: op.a⟩" {
		t.Fatalf("describe %q", got)
	}
	if got := r.describe(a.String()); got.(map[string]any)["unknown"] != "op.a" {
		t.Fatalf("describe of a whole marker: %v", got)
	}
	// a marker of another run, or a forged one, is an Unknown of unknown origin
	other := newRuntime(nil, nil, 0, nil)
	other.setMode("check", "r2")
	if got := r.unknownsIn(starlark.String(other.unknown("op.c").String())); len(got) != 1 || got[0] != "a forged marker" {
		t.Fatalf("other run: %v", got)
	}
}

func TestTypesTakeUnknown(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "r1")
	u := r.unknown("op.x")
	for _, k := range []string{"bool", "int", "float", "string", "path", "duration", "list", "map", "secret"} {
		typ := &Type{kind: k, elem: &Type{kind: "string"}}
		if v, err := typ.Check(u, "f"); err != nil || v != u {
			t.Errorf("%s: %v %v", k, v, err)
		}
	}
	for _, k := range []string{"duration", "enum", "path"} {
		typ := &Type{kind: k, values: []string{"a"}}
		s := starlark.String("x" + u.String())
		if _, err := typ.Check(s, "f"); err != nil {
			t.Errorf("%s with a marker: %v", k, err)
		}
	}
}
