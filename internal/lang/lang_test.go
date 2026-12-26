package lang

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.starlark.net/starlark"

	"github.com/dihedron/sidera/internal/event"
	"github.com/dihedron/sidera/internal/fleet"
	"github.com/dihedron/sidera/internal/sched"
)

// project writes files under a new project root.
func project(t testing.TB, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type recEvents struct {
	mu  sync.Mutex
	got []event.Event
}

func (r *recEvents) Emit(taskID string, typ event.Type, attrs map[string]any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.got = append(r.got, event.Event{TaskID: taskID, Type: typ, Attrs: attrs})
	return nil
}

func (r *recEvents) of(typ event.Type) []event.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []event.Event
	for _, e := range r.got {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

const testFleet = `
group("web", vars = {"env": "prod", "port": 80})
group("db", vars = {"env": "prod"})
for i in range(3):
    host("web-0%d" % i, address = "10.0.1.%d" % i, groups = ["web"])
host("db-01", address = "10.0.2.1", groups = ["db"], vars = {"role": "primary", "pw": secret("env:DB_PW")})
`

func testInv(t testing.TB) *fleet.Fleet {
	t.Helper()
	dir := project(t, map[string]string{"fleet.star": testFleet})
	inv, err := LoadFleet([]string{filepath.Join(dir, "fleet.star")}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

type runCase struct {
	files  map[string]string
	entry  string
	opts   RunOptions
	loader LoaderOptions
}

// course loads site.star from files and runs it.
func course(t testing.TB, c runCase) (starlark.Value, *recEvents, error) {
	t.Helper()
	dir := project(t, c.files)
	c.loader.Root = dir
	l, err := NewLoader(c.loader)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	p, err := Load(l, filepath.Join(dir, "site.star"), c.entry)
	if err != nil {
		return nil, nil, err
	}
	ev := &recEvents{}
	c.opts.Events = ev
	if c.opts.RunID == "" {
		c.opts.RunID = "r1"
	}
	v, err := p.Run(context.Background(), c.opts)
	return v, ev, err
}

func siteFiles(src string) map[string]string { return map[string]string{"site.star": src} }

func mustRun(t *testing.T, c runCase) (starlark.Value, *recEvents) {
	t.Helper()
	v, ev, err := course(t, c)
	if err != nil {
		t.Fatal(err)
	}
	return v, ev
}

func wantErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

// --- Termination (spec §3): each mechanism has a test. ---

func TestNoWhile(t *testing.T) {
	_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    while True:\n        pass\n")})
	wantErr(t, err, "while")
}

func TestNoRecursion(t *testing.T) {
	_, _, err := course(t, runCase{files: siteFiles("def f(n):\n    return f(n - 1)\n\ndef main(ctx):\n    return f(3)\n")})
	wantErr(t, err, "called recursively")
	_, _, err = course(t, runCase{files: siteFiles("def f(n):\n    return g(n)\n\ndef g(n):\n    return f(n)\n\ndef main(ctx):\n    return f(3)\n")})
	wantErr(t, err, "called recursively")
}

func TestStepBudget(t *testing.T) {
	src := "def main(ctx):\n    n = 0\n    for i in range(10 * 1000 * 1000 * 1000):\n        n += i\n    return n\n"
	_, _, err := course(t, runCase{files: siteFiles(src), opts: RunOptions{MaxSteps: 10_000}})
	wantErr(t, err, "step budget exhausted (10000 steps)")
	// attempt and retry do not hide it.
	src = "def spin():\n    for i in range(10 * 1000 * 1000 * 1000):\n        pass\n\ndef main(ctx):\n    o = attempt(spin)\n    return retry(spin, attempts = 2)\n"
	_, _, err = course(t, runCase{files: siteFiles(src), opts: RunOptions{MaxSteps: 10_000}})
	wantErr(t, err, "step budget exhausted")
	// Each task has its own budget: three bodies of 6000 steps fit a budget of 10000 each.
	src = `
def body(h):
    n = 0
    for i in range(800):
        n += i
    return n

def main(ctx):
    return parallel(ctx.fleet.group("web"), body).values()
`
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{MaxSteps: 10_000, Fleet: testInv(t)}})
	if v.String() != "[319600, 319600, 319600]" {
		t.Fatalf("v = %s", v)
	}
	// Module top levels have a budget too.
	_, _, err = course(t, runCase{files: siteFiles("X = [i for i in range(10 * 1000 * 1000)]\ndef main(ctx):\n    pass\n"), loader: LoaderOptions{MaxSteps: 1000}})
	wantErr(t, err, "too many steps")
}

func TestRunDeadlineStopsComputation(t *testing.T) {
	src := "def main(ctx):\n    for i in range(1000 * 1000 * 1000 * 1000):\n        pass\n"
	start := time.Now()
	_, _, err := course(t, runCase{files: siteFiles(src), opts: RunOptions{MaxSteps: 1 << 62, Sched: sched.Options{RunTimeout: 50 * time.Millisecond}}})
	wantErr(t, err, "deadline exceeded")
	if time.Since(start) > 5*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
}

// --- Determinism: no clock, randomness, environment or file system. ---

func TestNothingAmbient(t *testing.T) {
	for _, name := range []string{"time", "random", "os", "env", "getenv", "open", "now", "sleep", "exec", "http", "math"} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + name + "\n")})
		wantErr(t, err, "undefined: "+name)
	}
	got := slices.Sorted(func(yield func(string) bool) {
		for k := range programBuiltins() {
			if !yield(k) {
				return
			}
		}
	})
	want := []string{"assert_", "attempt", "fail", "format", "host", "hostset", "is_known", "join", "json", "log", "parallel", "param", "params", "provides", "re", "record", "requires", "retry", "secret", "serial", "spawn", "struct", "template", "tools", "wait_for", "yaml"}
	if !slices.Equal(got, want) {
		t.Fatalf("builtins %v: review every addition against spec §3 (determinism)", got)
	}
	// The only time is the run's start, through ctx.
	v, _ := mustRun(t, runCase{files: siteFiles("def main(ctx):\n    return ctx.now\n"), opts: RunOptions{Now: time.Date(2026, 12, 19, 8, 0, 0, 0, time.FixedZone("CET", 3600))}})
	if v.String() != `"2026-12-19T07:00:00Z"` {
		t.Fatalf("now = %s", v)
	}
}

// --- Loader ---

func TestLoader(t *testing.T) {
	files := map[string]string{
		"site.star":       "load(\"//lib/a.star\", \"a\")\nload(\"@std//dicts.star\", \"merge\")\ndef main(ctx):\n    return merge(a, {\"z\": 1})\n",
		"lib/a.star":      "load(\"//lib/b.star\", \"b\")\na = {\"a\": b}\n",
		"lib/b.star":      "b = [1, 2]\n",
		"cycle/x.star":    "load(\"//cycle/y.star\", \"y\")\nx = 1\n",
		"cycle/y.star":    "load(\"//cycle/x.star\", \"x\")\ny = 1\n",
		"bad/mutate.star": "load(\"//lib/b.star\", \"b\")\nb.append(3)\n",
		"bad/print.star":  "print(\"hello\")\nv = 1\n",
		"outside.txt":     "",
	}
	dir := project(t, files)
	var printed []string
	l, err := NewLoader(LoaderOptions{Root: dir, Print: func(label, msg string) { printed = append(printed, label+": "+msg) }})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	p, err := Load(l, filepath.Join(dir, "site.star"), "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Label != "//site.star" || p.Entry != "main" || l.Dir() == "" {
		t.Fatalf("program %+v", p)
	}
	if got := l.Modules(); !slices.Equal(got, []string{"//lib/b.star", "//lib/a.star", "@std//dicts.star", "//site.star"}) {
		t.Fatalf("modules %v", got)
	}
	v, err := p.Run(context.Background(), RunOptions{})
	if err != nil || v.String() != `{"a": [1, 2], "z": 1}` {
		t.Fatalf("run = %v, %v", v, err)
	}
	if _, err := l.Load("//lib/b.star"); err != nil {
		t.Fatal("cached module", err)
	}
	if _, err := l.Load("//bad/print.star"); err != nil || len(printed) != 1 || printed[0] != "//bad/print.star: hello" {
		t.Fatalf("print: %v %v", printed, err)
	}
	for label, want := range map[string]string{
		"//cycle/x.star":                 "load cycle: //cycle/x.star -> //cycle/y.star -> //cycle/x.star",
		"//bad/mutate.star":              "frozen",
		"//../x.star":                    "invalid path",
		"//lib/../lib/b.star":            "invalid path",
		"///etc/passwd.star":             "invalid path",
		"//outside.txt":                  "modules end in .star",
		"lib/b.star":                     "a module is //path",
		"@std//nope.star":                "no such module in the standard library",
		"@std//../x.star":                "invalid path",
		"@op//pkg":                       "no plugin provides the operation namespace \"pkg\"",
		"@op//p-kg":                      "invalid operation namespace",
		"@git//github.com/x/y":           "HOST/OWNER/REPO:PATH@REF",
		"@git//github.com/x/y:a.star@v1": "not available here",
	} {
		_, err := l.Load(label)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Load(%s) err = %v, want %q", label, err, want)
		}
	}
	if _, err := l.Load("//missing.star"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing module: %v", err)
	}
	if _, err := l.Label(filepath.Join(dir, "..", "elsewhere.star")); err == nil {
		t.Fatal("label outside root accepted")
	}
	if _, err := NewLoader(LoaderOptions{Root: filepath.Join(dir, "nope")}); err == nil {
		t.Fatal("missing root accepted")
	}
}

func TestLoaderSymlinkEscape(t *testing.T) {
	outside := project(t, map[string]string{"evil.star": "x = 1\n"})
	dir := project(t, siteFiles("def main(ctx):\n    pass\n"))
	if err := os.Symlink(filepath.Join(outside, "evil.star"), filepath.Join(dir, "evil.star")); err != nil {
		t.Skip("no symlinks:", err)
	}
	l, err := NewLoader(LoaderOptions{Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if _, err := l.Load("//evil.star"); err == nil {
		t.Fatal("symlink out of the root followed")
	}
}

func TestLoaderOps(t *testing.T) {
	ops := func(ns string) (starlark.StringDict, error) {
		if ns != "pkg" {
			return nil, fmt.Errorf("unknown namespace %q", ns)
		}
		return starlark.StringDict{"pkg": starlark.String("pkg-module")}, nil
	}
	v, _ := mustRun(t, runCase{files: siteFiles("load(\"@op//pkg\", \"pkg\")\ndef main(ctx):\n    return pkg\n"), loader: LoaderOptions{Ops: ops}})
	if v.String() != `"pkg-module"` {
		t.Fatalf("v = %s", v)
	}
	_, _, err := course(t, runCase{files: siteFiles("load(\"@op//cmd\", \"cmd\")\ndef main(ctx):\n    pass\n"), loader: LoaderOptions{Ops: ops}})
	wantErr(t, err, "unknown namespace \"cmd\"")
}

func TestModuleTooBig(t *testing.T) {
	_, _, err := course(t, runCase{files: map[string]string{
		"site.star": "load(\"//big.star\", \"x\")\ndef main(ctx):\n    pass\n",
		"big.star":  "x = 1\n" + strings.Repeat("#", MaxModuleSize),
	}})
	wantErr(t, err, "larger than")
}

func TestEntry(t *testing.T) {
	for src, want := range map[string]string{
		"x = 1\n":                                "no function main",
		"main = 1\n":                             "must be a function of one parameter",
		"def main():\n    pass\n":                "must be a function of one parameter",
		"def main(ctx, *a):\n    pass\n":         "must be a function of one parameter",
		"PARAMS = 1\ndef main(ctx):\n    pass\n": "PARAMS must be made by params",
	} {
		_, _, err := course(t, runCase{files: siteFiles(src)})
		wantErr(t, err, want)
	}
	v, _ := mustRun(t, runCase{files: siteFiles("def other(ctx):\n    return ctx.mode\n"), entry: "other"})
	if v.String() != `"apply"` {
		t.Fatalf("v = %s", v)
	}
	dir := project(t, siteFiles("def main(ctx):\n    pass\n"))
	l, _ := NewLoader(LoaderOptions{Root: dir})
	defer func() { _ = l.Close() }()
	if _, err := Lint(l, filepath.Join(dir, "site.star"), "", nil); err != nil {
		t.Fatal(err)
	}
}

// --- Context and fleet ---

func TestContextAndFleet(t *testing.T) {
	src := `
def main(ctx):
    inv = ctx.fleet
    web = inv.group("web")
    db = inv.select("group:db")
    h = inv.host("db-01")
    both = web | db
    return struct(
        run_id = ctx.run_id,
        groups = inv.groups,
        limit = inv.limit,
        web = web.names(),
        all = len(inv.all()),
        both = [x.name for x in both],
        inter = len(both & db),
        minus = (both - db).names(),
        has = h in db and not (h in web),
        attrs = [h.name, h.address, h.port, h.user, h.become, h.groups, h.vars["role"], h.runtime, h.transport],
        pw = h.vars["pw"].ref,
        same = inv.host("db-01") == h,
        truth = [bool(web), bool(inv.select("var:nope exists"))],
        index = web[1].name,
        str = str(db),
    )
`
	v, ev := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{RunID: "run-7", Fleet: testInv(t)}})
	for _, want := range []string{
		`run_id = "run-7"`, `groups = ("web", "db")`, `limit = ""`, `web = ["web-00", "web-01", "web-02"]`, "all = 4",
		`both = ["web-00", "web-01", "web-02", "db-01"]`, "inter = 1", `minus = ["web-00", "web-01", "web-02"]`, "has = True",
		`attrs = ["db-01", "10.0.2.1", 22, "", "", ("db",), "primary", False, "ssh"]`, `pw = "env:DB_PW"`, "same = True",
		"truth = [True, False]", `index = "web-01"`, `str = "hostset([\"db-01\"])"`,
	} {
		if !strings.Contains(v.String(), want) {
			t.Fatalf("missing %q in\n%s", want, v)
		}
	}
	w := ev.of(event.Warn)
	if len(w) != 1 || w[0].Attrs["selection"] != "var:nope exists" || w[0].Attrs["site"] != "site.star:21" {
		t.Fatalf("warnings %+v", w)
	}
	for src, want := range map[string]string{
		`ctx.fleet.group("nope")`:                           "no group \"nope\"",
		`ctx.fleet.host("nope")`:                            "no host \"nope\"",
		`ctx.fleet.select("(")`:                             "selection",
		`ctx.fleet.all() | 1`:                               "unknown binary op",
		`1 in ctx.fleet.all()`:                              "needs a host",
		`{ctx.fleet.all(): 1}`:                              "cannot be hashed",
		`ctx.fleet.host("db-01") < ctx.fleet.host("db-01")`: "cannot be ordered",
		`ctx.fleet.host("db-01").vars["pw"] == 1`:           "",
	} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + src + "\n"), opts: RunOptions{Fleet: testInv(t)}})
		if want == "" {
			continue
		}
		wantErr(t, err, want)
	}
}

func TestLimitedFleet(t *testing.T) {
	inv, err := testInv(t).Limit("group:web")
	if err != nil {
		t.Fatal(err)
	}
	src := "def main(ctx):\n    return [ctx.fleet.limit, len(ctx.fleet.all()), len(ctx.fleet.select(\"group:db\"))]\n"
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: inv}})
	if v.String() != `["group:web", 3, 0]` {
		t.Fatalf("v = %s", v)
	}
	_, _, err = course(t, runCase{files: siteFiles("def main(ctx):\n    return ctx.fleet.host(\"db-01\")\n"), opts: RunOptions{Fleet: inv}})
	wantErr(t, err, "outside --limit")
}

func TestRuntimeHosts(t *testing.T) {
	src := `
def main(ctx):
    new = host("web-09", address = "10.0.1.9", user = "debian", groups = ["web"], vars = {"k": secret("env:K")})
    web = ctx.fleet.group("web") | hostset([new])
    return [new.runtime, new.port, web.names(), len(hostset()), new.vars["k"].ref]
`
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: testInv(t)}})
	if v.String() != `[True, 22, ["web-00", "web-01", "web-02", "web-09"], 0, "env:K"]` {
		t.Fatalf("v = %s", v)
	}
	// jump: a host of the fleet by name, or a host value made at run time
	chain := `
def main(ctx):
    vm = host("vm", address = "10.0.0.20", jump = "web-00")
    ct = host("ct", address = "10.60.1.10", jump = vm)
    return [vm.jump, ct.jump, host("direct").jump]
`
	if v, _ := mustRun(t, runCase{files: siteFiles(chain), opts: RunOptions{Fleet: testInv(t)}}); v.String() != `["web-00", "vm", ""]` {
		t.Fatalf("jump: %s", v)
	}
	for src, want := range map[string]string{
		`host("web-00")`:                       "web-00",
		`host("x", jump = 1)`:                  "jump",
		`host("x", groups = [1])`:              "groups[0]",
		`host("x", vars = {"k": [1, {1: 2}]})`: "vars[\"k\"]: [1]: dict key 1 is not a string",
		`hostset([1])`:                         "want a host",
		`host("bad name")`:                     "bad name",
	} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + src + "\n"), opts: RunOptions{Fleet: testInv(t)}})
		wantErr(t, err, want)
	}
	_, _, err := course(t, runCase{files: siteFiles("X = host(\"a\")\ndef main(ctx):\n    pass\n")})
	wantErr(t, err, "only available while the course applys")
}

// --- Concurrency builtins ---

func TestParallelAndPerHost(t *testing.T) {
	src := `
def main(ctx):
    seen = []
    def body(h):
        if h.name == "web-01":
            fail("broken " + h.name)
        return h.name.upper()
    res = parallel(ctx.fleet.group("web"), body, max_fail = 1)
    o = res[ctx.fleet.host("web-01")]
    return struct(
        values = res.values(),
        ok = res.ok().names(),
        failed = res.failed().names(),
        all_ok = res.all_ok,
        n = len(res),
        err = [o.ok, o.error.kind, o.error.message],
        items = [(h.name, out.ok) for h, out in res.items()],
        keys = [h.name for h in res],
        missing = ctx.fleet.host("db-01") in res,
    )
`
	v, ev := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: testInv(t)}})
	for _, want := range []string{
		`values = ["WEB-00", "WEB-02"]`, `ok = ["web-00", "web-02"]`, `failed = ["web-01"]`, "all_ok = False", "n = 3",
		`err = [False, "fail", "broken web-01"]`, `items = [("web-00", True), ("web-01", False), ("web-02", True)]`,
		`keys = ["web-00", "web-01", "web-02"]`, "missing = False",
	} {
		if !strings.Contains(v.String(), want) {
			t.Fatalf("missing %q in\n%s", want, v)
		}
	}
	ids := map[string]bool{}
	for _, e := range ev.of(event.TaskStart) {
		ids[e.TaskID] = true
	}
	if !ids["main/parallel@site.star:8/web-01"] {
		t.Fatalf("task ids %v", ids)
	}
	_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return parallel(ctx.fleet.group(\"web\"), lambda h: fail(\"x\"))\n"), opts: RunOptions{Fleet: testInv(t)}})
	var fe *sched.FailError
	if !errors.As(err, &fe) || fe.Failed != 3 {
		t.Fatalf("err = %v", err)
	}
}

func TestFreezing(t *testing.T) {
	src := `
def main(ctx):
    acc = []
    def body(h):
        acc.append(h.name)
    return parallel(ctx.fleet.group("web"), body, max_fail = "100%").failed().names()
`
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: testInv(t)}})
	if v.String() != `["web-00", "web-01", "web-02"]` {
		t.Fatalf("bodies mutated a shared list: %s", v)
	}
	src = `
def main(ctx):
    def body(h):
        mine = [h.name]
        mine.append("x")
        return mine
    out = parallel(ctx.fleet.group("web"), body).values()
    attempt(lambda: out[0].append(1))
    return attempt(lambda: out[0].append(1)).error.message
`
	v, _ = mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: testInv(t)}})
	if !strings.Contains(v.String(), "frozen") {
		t.Fatalf("returned values not frozen: %s", v)
	}
}

func TestSerialSpawnJoin(t *testing.T) {
	src := `
def tier(name, n = 1):
    return "%s x%d" % (name, n)

def main(ctx):
    order = serial(ctx.fleet.group("web"), lambda h: h.name, batch = [1, "50%"], pause = "1s", max_fail = 0)
    a = spawn(tier, "db")
    b = spawn(tier, "web", n = 3)
    c = spawn(fail, "no")
    got = join([a, b, c], max_fail = 1)
    return [order.values(), got[0], got[1], got[2].ok, got[2].error.message]
`
	var slept []time.Duration
	sleep := func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: testInv(t), Sched: sched.Options{Sleep: sleep}}})
	if v.String() != `[["web-00", "web-01", "web-02"], "db x1", "web x3", False, "no"]` {
		t.Fatalf("v = %s", v)
	}
	if len(slept) != 1 || slept[0] != time.Second { // batches of 1, then 2
		t.Fatalf("pauses %v", slept)
	}
	for src, want := range map[string]string{
		`spawn(lambda: 1)`:         "never joined",
		`join([1])`:                "want a future",
		`join([spawn(fail, "x")])`: "1 of 1 failed",
		`spawn()`:                  "missing function",
		`spawn(1)`:                 "want a function",
		`parallel(1, lambda h: h)`: "want a hostset",
		`parallel(ctx.fleet.all(), lambda h: h, max_fail = "x")`: "invalid percentage",
		`parallel(ctx.fleet.all(), lambda h: h, max_fail = -1)`:  "out of range",
		`parallel(ctx.fleet.all(), lambda h: h, max_fail = [])`:  "want a number or a percentage",
		`serial(ctx.fleet.all(), lambda h: h, batch = 0)`:        "out of range",
		`serial(ctx.fleet.all(), lambda h: h, batch = [])`:       "empty list",
		`serial(ctx.fleet.all(), lambda h: h, batch = "0%")`:     "invalid percentage",
		`serial(ctx.fleet.all(), lambda h: h, batch = 1.5)`:      "want a number or a percentage",
		`serial(ctx.fleet.all(), lambda h: h, pause = "soon")`:   "invalid duration",
		`serial(1, lambda h: h)`:                                 "want a hostset",
		`serial(ctx.fleet.all(), lambda h: h, max_fail = "1")`:   "invalid percentage",
		`join([], max_fail = "x")`:                               "invalid percentage",
	} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + src + "\n"), opts: RunOptions{Fleet: testInv(t)}})
		wantErr(t, err, want)
	}
	// A single host is a set of one.
	v, _ = mustRun(t, runCase{files: siteFiles("def main(ctx):\n    return parallel(ctx.fleet.host(\"db-01\"), lambda h: h.name).values()\n"), opts: RunOptions{Fleet: testInv(t)}})
	if v.String() != `["db-01"]` {
		t.Fatalf("v = %s", v)
	}
	for _, name := range []string{"parallel(hostset(), len)", "serial(hostset(), len)", "spawn(len)", "join([])"} {
		_, _, err := course(t, runCase{files: siteFiles("X = " + name + "\ndef main(ctx):\n    pass\n")})
		wantErr(t, err, "only available while the course applys")
	}
}

// --- Data and error builtins ---

func TestAttemptRetry(t *testing.T) {
	src := `
def main(ctx):
    calls = {"n": 0}
    def flaky():
        calls["n"] += 1
        if calls["n"] < 3:
            fail("try %d" % calls["n"])
        return calls["n"]
    ok = attempt(lambda x, y = 1: x + y, 1, y = 2)
    bad = attempt(fail, "boom")
    return [ok.ok, ok.value, ok.error, bad.ok, bad.value, bad.error.kind, bad.error.message, retry(flaky, attempts = 3, delay = "2s", backoff = 2.0)]
`
	var slept []time.Duration
	sleep := func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Sleep: sleep}})
	if v.String() != `[True, 3, None, False, None, "fail", "boom", 3]` {
		t.Fatalf("v = %s", v)
	}
	if !slices.Equal(slept, []time.Duration{2 * time.Second, 4 * time.Second}) {
		t.Fatalf("slept %v", slept)
	}
	for src, want := range map[string]string{
		`retry(lambda: fail("x"), attempts = 2, delay = "1s")`:               "2 attempts failed, the last with: x",
		`retry(lambda: 1, attempts = 0)`:                                     "attempts 0 out of range",
		`retry(lambda: 1, backoff = 0.5)`:                                    "backoff 0.5 out of range",
		`retry(lambda: 1, delay = "0s")`:                                     "out of range",
		`attempt()`:                                                          "missing function",
		`attempt(1)`:                                                         "want a function",
		`wait_for(None)`:                                                     "want host",
		`wait_for(host("h"))`:                                                "cannot be reached here",
		`wait_for(host("h"), condition = "http")`:                            "unknown condition",
		`wait_for(host("h"), condition = "port")`:                            "want port =",
		`wait_for(host("h"), port = 80)`:                                     "want port =",
		`wait_for(host("h"), condition = "port", port = 99999)`:              "out of range",
		`wait_for(host("h"), condition = "regex", path = "/x", regex = "(")`: "missing closing",
		`hostset([host("h")]).filter(1)`:                                     "want callable",
		`wait_for(host("h"), timeout = "x")`:                                 "invalid duration",
		`assert_(1 == 2, "math")`:                                            "math",
		`assert_(False)`:                                                     "assertion failed",
	} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + src + "\n"), opts: RunOptions{Sleep: sleep}})
		wantErr(t, err, want)
	}
	if _, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return assert_(True)\n")}); err != nil {
		t.Fatal(err)
	}
	_, _, err := course(t, runCase{files: siteFiles("X = retry(len)\ndef main(ctx):\n    pass\n")})
	wantErr(t, err, "only available while the course applys")
	// A retry pause stops when the run does.
	ctxSleep := func(context.Context, time.Duration) error { return context.Canceled }
	_, _, err = course(t, runCase{files: siteFiles("def main(ctx):\n    return retry(lambda: fail(\"x\"))\n"), opts: RunOptions{Sleep: ctxSleep}})
	wantErr(t, err, "canceled")
}

func TestLogAndPrint(t *testing.T) {
	src := `
def main(ctx):
    print("hi")
    log.info("started", n = 1, tags = ["a"], pw = secret("env:X"), fn = len)
    log.warn("careful")
    log.debug("detail")
`
	_, ev := mustRun(t, runCase{files: siteFiles(src)})
	logs := ev.of(event.Log)
	if len(logs) != 3 || logs[0].Attrs["msg"] != "hi" || logs[0].Attrs["site"] != "site.star:3" || logs[0].TaskID != "main" {
		t.Fatalf("logs %+v", logs)
	}
	a := logs[1].Attrs
	if a["n"] != int64(1) || a["pw"] != "<secret>" || a["fn"] != "<built-in function len>" || fmt.Sprint(a["tags"]) != "[a]" || a["level"] != "info" {
		t.Fatalf("attrs %+v", a)
	}
	if w := ev.of(event.Warn); len(w) != 1 || w[0].Attrs["msg"] != "careful" {
		t.Fatalf("warn %+v", w)
	}
	_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    log.info(\"x\", msg = 1)\n")})
	wantErr(t, err, "reserved")
	_, _, err = course(t, runCase{files: siteFiles("def main(ctx):\n    log.info()\n")})
	wantErr(t, err, "got 0 arguments")
}

func TestSecretValue(t *testing.T) {
	src := `
def main(ctx):
    s = secret("vault:kv/db#password")
    return [str(s), s.ref, type(s), bool(s), dir(s)]
`
	v, _ := mustRun(t, runCase{files: siteFiles(src)})
	if v.String() != `["<secret>", "vault:kv/db#password", "secret", True, ["ref"]]` {
		t.Fatalf("v = %s", v)
	}
	for src, want := range map[string]string{
		`secret("x")`:                                          "want backend:location",
		`secret("env:A") + "x"`:                                "unknown binary op",
		`secret("env:A") == secret("env:A")`:                   "cannot be compared",
		`{secret("env:A"): 1}`:                                 "cannot be hashed",
		`json.encode(secret("env:A"))`:                         "a secret cannot be encoded",
		`template.render("{{.s}}", s = secret("env:A")) + "x"`: "unknown binary op",
	} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + src + "\n")})
		wantErr(t, err, want)
	}
}

func TestDataBuiltins(t *testing.T) {
	src := `
def main(ctx):
    doc = yaml.decode("a: 1\nb: [x, 2.5, true, null]\nc: {d: '08'}\n")
    return [
        doc,
        json.decode(json.encode({"k": [1, 2]})),
        template.render("{{.name}} on {{.port}}{{range .xs}} {{.}}{{end}}", name = "web", port = 80, xs = ["a", "b"]),
        struct(a = 1).a,
        yaml.decode(""),
    ]
`
	v, _ := mustRun(t, runCase{files: siteFiles(src)})
	if v.String() != `[{"a": 1, "b": ["x", 2.5, True, None], "c": {"d": "08"}}, {"k": [1, 2]}, "web on 80 a b", 1, None]` {
		t.Fatalf("v = %s", v)
	}
	for src, want := range map[string]string{
		`yaml.decode("a: &x 1\nb: *x\n")`: "anchors and aliases",
		`yaml.decode("--- 1\n--- 2\n")`:   "more than one document",
		`yaml.decode("1: a\n")`:           "keys must be strings",
		`yaml.decode("a: 1\na: 2\n")`:     "repeated",
		`yaml.decode("a: !custom x\n")`:   "tag !custom",
		`yaml.decode("a: .nan\n")`:        "not a plain number",
		`yaml.decode("a: [")`:             "yaml",
		`template.render("{{.missing}}")`: "missing",
		`template.render("{{")`:           "template",
		`template.render("x", f = len)`:   "cannot use a value of type builtin_function_or_method",
		`template.render("{{range .n}}{{.}}{{end}}", n = list(range(300000)))`: "larger than",
	} {
		_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return " + src + "\n")})
		wantErr(t, err, want)
	}
	deep := strings.Repeat("[", maxDepth+2) + strings.Repeat("]", maxDepth+2)
	if _, err := DecodeYAML([]byte(deep)); err == nil {
		t.Fatal("deep YAML accepted")
	}
	if _, err := DecodeYAML(make([]byte, MaxYAMLSize+1)); err == nil {
		t.Fatal("big YAML accepted")
	}
}

func TestWaitFor(t *testing.T) {
	src := `
def main(ctx):
    up = wait_for(host("up"))
    down = attempt(wait_for, host("down"), timeout = "10ms")
    key = attempt(wait_for, host("key"))
    wait_for(host("down"), condition = "port", port = 80)
    wait_for(host("down"), condition = "regex", path = "/log", regex = "^ready$")
    return [up, down.ok, down.error.kind, down.error.host, down.error.message, key.error.kind]
`
	reach := func(ctx context.Context, h *fleet.Host, c Condition) error {
		if c.Kind == "port" && c.Port == 80 || c.Kind == "regex" && c.Regex.MatchString("a\nready") {
			return nil
		}
		switch h.Name {
		case "up":
			return nil
		case "key":
			return errors.New("wrong key")
		}
		<-ctx.Done()
		return &OpError{Kind: "unreachable", Message: "gave up"}
	}
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Reach: reach}})
	if v.String() != `[None, False, "unreachable", "down", "wait_for: down: gave up", "unreachable"]` {
		t.Errorf("%s", v)
	}
	// the end of the run is not a host that does not answer
	_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    return attempt(wait_for, host(\"down\"))\n"),
		opts: RunOptions{Reach: reach, Sched: sched.Options{RunTimeout: 50 * time.Millisecond}}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

func TestFleetAccess(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "fleet.star")
	load := func(src string) (*fleet.Fleet, error) {
		if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		return LoadFleet([]string{file}, 0)
	}
	inv, err := load(`
group("dmz", jump = "bastion", become_password = secret("env:SUDO"))
host("bastion", groups = ["dmz"])
host("web", groups = ["dmz"], password = secret("env:PW"),
     host_key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIE5i3JjDUaFwYb/wsfX2e/7oPtvcZMzxoQ+NyO4Y53UT root@web\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	if h := inv.Host("web"); h.Jump != inv.Host("bastion") || h.Password.String() != "env:PW" || h.BecomePassword.String() != "env:SUDO" || len(h.HostKeys) != 1 || inv.Host("bastion").HostKeys != nil {
		t.Errorf("%+v", h)
	}
	for src, want := range map[string]string{
		`host("a", password = "x")`:         "want secret",
		`group("a", become_password = "x")`: "want secret",
		`host("a", jump = "b")`:             "unknown jump host",
		`host("a", host_key = 1)`:           "host a: host_key: want a string",
		`host("a", host_key = "nope")`:      "host a: host_key line 1: not a public key",
	} {
		_, err := load(src)
		wantErr(t, err, want)
	}
	a := access{password: &Secret{value: []byte("x")}}
	_, err = a.Access()
	wantErr(t, err, "an operation returned")
}

func TestHostSetFilter(t *testing.T) {
	src := "def main(ctx):\n    return ctx.fleet.all().filter(lambda h: h.name != \"web-01\").names()\n"
	v, _ := mustRun(t, runCase{files: siteFiles(src), opts: RunOptions{Fleet: testInv(t)}})
	if strings.Contains(v.String(), "web-01") || !strings.Contains(v.String(), "web-02") {
		t.Errorf("%s", v)
	}
}
