package course

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/event"
	"github.com/dihedron/sidera/internal/exitcode"
	"github.com/dihedron/sidera/internal/logbook"
	"github.com/dihedron/sidera/internal/redact"
)

func project(t *testing.T, files map[string]string) string {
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

const fleetSrc = `
group("web", vars = {"env": "prod"})
host("web-01", address = "10.0.0.1", groups = ["web"])
host("web-02", address = "10.0.0.2", groups = ["web"])
host("db-01", vars = {"pw": secret("env:PW")})
`

const siteSrc = `
load("//lib/x.star", "double")

PARAMS = params(n = param.int(default = 1, doc = "how many"), who = param.string())

def main(ctx):
    print("hello " + ctx.params.who)
    return parallel(ctx.fleet.all(), lambda h: double(ctx.params.n)).values()

def broken(ctx):
    fail("on purpose")

def spin(ctx):
    for i in range(1000 * 1000 * 1000 * 1000):
        pass
`

func files() map[string]string {
	return map[string]string{
		"sidera.lock": "",
		"fleet.star":  fleetSrc,
		"site.star":   siteSrc,
		"lib/x.star":  "def double(n):\n    return 2 * n\n",
	}
}

func newRun(dir, target string, params ...string) *Apply {
	c := &Apply{Params: params, Timeout: "4h", OpTimeout: "10m", Dir: filepath.Join(dir, ".sidera", "runs"), Output: "json"}
	c.Args.Course = target
	return c
}

func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	old := Stdout
	Stdout = &out
	t.Cleanup(func() { Stdout = old })
	return &out
}

func onlyRun(t *testing.T, dir string) logbook.Summary {
	t.Helper()
	runs, err := logbook.List(filepath.Join(dir, ".sidera", "runs"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs %v, %v", runs, err)
	}
	return runs[0]
}

func TestRunOK(t *testing.T) {
	dir := project(t, files())
	out := capture(t)
	c := newRun(dir, filepath.Join(dir, "site.star"), "n=21", "who=you")
	c.Limit = "group:web"
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	s := onlyRun(t, dir)
	if s.Status != logbook.StatusOK || s.Course != filepath.Join(dir, "site.star")+":main" || s.Mode != "apply" {
		t.Fatalf("summary %+v", s)
	}
	for _, want := range []string{`"type":"run.start"`, `"msg":"hello you"`, `"main":[42,42]`, `"type":"fleet.built"`, `"limit":"group:web"`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %s in\n%s", want, out)
		}
	}
	snap, err := os.ReadFile(filepath.Join(dir, ".sidera", "runs", s.RunID, "fleet.json"))
	if err != nil {
		t.Fatal(err)
	}
	var hosts []map[string]any
	if err := json.Unmarshal(snap, &hosts); err != nil || len(hosts) != 2 {
		t.Fatalf("snapshot %s, %v", snap, err)
	}
	if p, _ := os.ReadFile(filepath.Join(dir, ".sidera", "runs", s.RunID, "params.json")); !strings.Contains(string(p), `"n": "21"`) {
		t.Fatalf("params snapshot %s", p)
	}
}

func TestSnapshotRedactsSecrets(t *testing.T) {
	fs := files()
	fs["fleet.star"] = `
host("web-01", vars = {
    "db_password": "plain-password-123",
    "ref_password": secret("env:PW"),
    "nested": {"api_token": "tok-secret-456", "ok": "visible"},
})
`
	fs["site.star"] = `
PARAMS = params(api_token = param.string(), env = param.string())
def main(ctx):
    return ctx.params.env
`
	dir := project(t, fs)
	capture(t)
	c := newRun(dir, filepath.Join(dir, "site.star"), "api_token=ghp_supersecret", "env=prod")
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	s := onlyRun(t, dir)
	invBytes, err := os.ReadFile(filepath.Join(dir, ".sidera", "runs", s.RunID, "fleet.json"))
	if err != nil {
		t.Fatal(err)
	}
	invText := string(invBytes)
	for _, leaked := range []string{"plain-password-123", "tok-secret-456"} {
		if strings.Contains(invText, leaked) {
			t.Errorf("fleet.json leaked %q:\n%s", leaked, invText)
		}
	}
	if !strings.Contains(invText, `"env:PW"`) || !strings.Contains(invText, `"visible"`) {
		t.Errorf("fleet.json lost non-secret fields:\n%s", invText)
	}
	paramBytes, err := os.ReadFile(filepath.Join(dir, ".sidera", "runs", s.RunID, "params.json"))
	if err != nil {
		t.Fatal(err)
	}
	paramText := string(paramBytes)
	if strings.Contains(paramText, "ghp_supersecret") || !strings.Contains(paramText, `"api_token": "***"`) {
		t.Errorf("params.json not redacted:\n%s", paramText)
	}
}

func TestRunExitCodes(t *testing.T) {
	for name, tc := range map[string]struct {
		target string
		params []string
		mod    func(*Apply)
		files  map[string]string
		code   int
		msg    string
	}{
		"fail":        {target: "site.star:broken", params: []string{"who=x"}, code: exitcode.Failed, msg: "on purpose"},
		"timeout":     {target: "site.star:spin", params: []string{"who=x"}, mod: func(c *Apply) { c.Timeout = "50ms"; c.MaxSteps = 1 << 62 }, code: exitcode.Aborted, msg: "run stopped (context deadline exceeded)"},
		"budget":      {target: "site.star:spin", params: []string{"who=x"}, mod: func(c *Apply) { c.MaxSteps = 10000 }, code: exitcode.Aborted, msg: "step budget exhausted"},
		"params":      {target: "site.star", code: exitcode.Usage, msg: "parameter who is required"},
		"no entry":    {target: "site.star:nope", params: []string{"who=x"}, code: exitcode.Usage, msg: "no function nope"},
		"bad module":  {target: "site.star", params: []string{"who=x"}, files: map[string]string{"lib/x.star": "def double(\n"}, code: exitcode.Usage, msg: "lib/x.star:2"},
		"fleet":       {target: "site.star", params: []string{"who=x"}, files: map[string]string{"fleet.star": "host(1)\n"}, code: exitcode.Usage, msg: "fleet"},
		"limit":       {target: "site.star", params: []string{"who=x"}, mod: func(c *Apply) { c.Limit = "(" }, code: exitcode.Usage, msg: "--limit"},
		"param form":  {target: "site.star", params: []string{"who"}, code: exitcode.Usage, msg: "want name=value"},
		"param twice": {target: "site.star", params: []string{"who=a", "who=b"}, code: exitcode.Usage, msg: "given twice"},
		"timeout arg": {target: "site.star", mod: func(c *Apply) { c.Timeout = "x" }, code: exitcode.Usage, msg: "--timeout"},
		"op-timeout":  {target: "site.star", mod: func(c *Apply) { c.OpTimeout = "0s" }, code: exitcode.Usage, msg: "--op-timeout"},
		"forks":       {target: "site.star", mod: func(c *Apply) { c.Forks = new(int) }, code: exitcode.Usage, msg: "--forks 0"},
		"output":      {target: "site.star", mod: func(c *Apply) { c.Output = "xml" }, code: exitcode.Usage, msg: "xml"},
		"inv file":    {target: "site.star", mod: func(c *Apply) { c.Fleet = []string{"/nonexistent/inv.star"} }, code: exitcode.Usage, msg: "fleet: open"},
	} {
		t.Run(name, func(t *testing.T) {
			fs := files()
			for k, v := range tc.files {
				fs[k] = v
			}
			dir := project(t, fs)
			capture(t)
			c := newRun(dir, filepath.Join(dir, tc.target), tc.params...)
			if tc.mod != nil {
				tc.mod(c)
			}
			err := c.Execute(nil)
			if exitcode.Of(err) != tc.code || !strings.Contains(err.Error(), tc.msg) {
				t.Fatalf("err = %v (exit %d), want exit %d with %q", err, exitcode.Of(err), tc.code, tc.msg)
			}
		})
	}
}

func TestRunRecordDir(t *testing.T) {
	dir := project(t, files())
	capture(t)
	c := newRun(dir, filepath.Join(dir, "site.star"), "who=x")
	c.Dir = filepath.Join(dir, "site.star") // a file
	if err := c.Execute(nil); err == nil {
		t.Fatal("record under a file accepted")
	}
}

func TestSplit(t *testing.T) {
	for in, want := range map[string][2]string{
		"site.star":           {"site.star", "main"},
		"site.star:deploy":    {"site.star", "deploy"},
		`C:\x\site.star`:      {`C:\x\site.star`, "main"},
		"site.star:1x":        {"site.star:1x", "main"},
		"a:b/site.star:entry": {"a:b/site.star", "entry"},
	} {
		var tg Target
		tg.Args.Course = in
		f, e := tg.split()
		if f != want[0] || e != want[1] {
			t.Fatalf("split(%q) = %q, %q", in, f, e)
		}
	}
}

func TestLint(t *testing.T) {
	dir := project(t, files())
	out := capture(t)
	c := &Preflight{}
	c.Args.Course = filepath.Join(dir, "site.star")
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	want := "//site.star:main: ok\nmodules: //lib/x.star, //site.star\nparam n: int, default 1 (how many)\nparam who: string, required\n"
	if out.String() != want {
		t.Fatalf("lint:\n%s", out)
	}
	c.Args.Course = filepath.Join(dir, "site.star:nope")
	if err := c.Execute(nil); exitcode.Of(err) != exitcode.Usage {
		t.Fatalf("err = %v", err)
	}
	c.Args.Course = filepath.Join(dir, "site.star:PARAMS")
	if err := c.Execute(nil); exitcode.Of(err) != exitcode.Usage || !strings.Contains(err.Error(), "one parameter") {
		t.Fatalf("err = %v", err)
	}
}

// Lint finds the files that operations name.
func TestLintSources(t *testing.T) {
	fs := files()
	fs["site.star"] = `load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//local", "local")

def main(ctx):
    local.read(src = "missing.yaml")
    for h in ctx.fleet.select("host:*"):
        cmd.sh(h, src = "there.sh")
        cmd.ensure(h, src = "lost.sh")
        file.copy(h, src = "gone", dest = "/tmp/x")
        cmd.sh(h, src = "` + filepath.ToSlash(filepath.Join(t.TempDir(), "outside.sh")) + `")
        cmd.sh(h, src = h.name + ".sh")
`
	fs["there.sh"] = "true\n"
	dir := project(t, fs)
	capture(t)
	c := &Preflight{}
	c.Args.Course = filepath.Join(dir, "site.star")
	err := c.Execute(nil)
	want := "site.star:6:22: src \"missing.yaml\": no such file in the project\nsite.star:9:29: src \"lost.sh\": no such file in the project\nsite.star:10:28: src \"gone\": no such file in the project\nsite.star:12:13: cmd.sh: src is not a literal, so sidera cannot read the commands it runs"
	if exitcode.Of(err) != exitcode.Usage || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
}

// Lint finds a misspelled argument without running anything (M9).
func TestLintCalls(t *testing.T) {
	fs := files()
	fs["site.star"] = `load("@op//cmd", "cmd")

def main(ctx):
    for h in ctx.fleet.select("host:*"):
        cmd.sh(h, scirpt = "true")
        cmd.shh(h, script = "true")
        f = spawn(cmd.sh, h, script = "true")
`
	dir := project(t, fs)
	capture(t)
	c := &Preflight{}
	c.Args.Course = filepath.Join(dir, "site.star")
	err := c.Execute(nil)
	want := "site.star:5:19: cmd.sh: no argument scirpt (did you mean script?)\nsite.star:6:13: cmd has no operation shh (did you mean sh?)\nsite.star:7:9: the future f is never joined"
	if exitcode.Of(err) != exitcode.Usage || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
}

// course test runs the tests of spec sidera-course-test.md §2: one fails
// until the course stops on a failed install (§9, 1).
func TestCourseTest(t *testing.T) {
	const tests = `load("//web.star", "deploy")
load("@op//service", "service")
load("@op//local", "local")

def test_deploy_installs_then_restarts(ctx):
    web = [host("web1"), host("web2")]
    mock.op("pkg.package", returns = {"version": "1.25.3"}, changed = True)
    mock.op("service.restart")
    deploy(ctx, web)
    assert.eq(len(mock.calls("pkg.package")), 2)
    assert.eq(mock.calls("service.restart")[0].host, "web1")

def test_deploy_stops_on_a_failed_install(ctx):
    mock.op("pkg.package", fails = "precondition", message = "no repository")
    mock.op("service.restart")
    print("before")
    assert.fails(lambda: deploy(ctx, [host("web1")]), "no repository")
    assert.eq(mock.calls("service.restart"), [])

def test_waits_and_retries_at_once(ctx):
    wait_for(host("web1"))
    mock.op("service.restart", fails = "unreachable")
    r = attempt(retry, lambda: service.restart(host("web1"), name = "nginx"), attempts = 3, delay = "1h")
    assert.eq(r.ok, False)
    assert.eq(len(mock.calls("service.restart")), 3)

def test_reads_the_project(ctx):
    assert.eq(local.read(src = "lib/hello.txt").out.content, "hello {{.who}}\n")
    assert.eq(template.render(local.read(src = "lib/hello.txt").out.content, who = "web1"), "hello web1\n")
    assert.fails(lambda: local.read(src = "../outside.txt"))
    mock.op("local.read", returns = {"content": "mocked"})
    assert.eq(local.read(src = "lib/hello.txt").out.content, "mocked")
    assert.eq(len(mock.calls("local.read")), 4)
`
	course := func(body string) string {
		return `load("@op//pkg", "pkg")
load("@op//service", "service")

TOOLS = tools(provides = provides(packages = ["nginx"]))

def deploy(ctx, hosts):
    for h in hosts:
` + body
	}
	// the bug: a failed install is ignored, and the service restarted anyway
	fs := files()
	fs["web.star"] = course("        attempt(pkg.package, h, name = \"nginx\")\n        service.restart(h, name = \"nginx\")\n")
	fs["lib/web_test.star"] = tests
	fs["lib/hello.txt"] = "hello {{.who}}\n"
	fs[".hidden/x_test.star"] = "def test_x(ctx):\n    fail(\"hidden\")\n"
	dir := project(t, fs)
	out := capture(t)
	c := &Test{}
	c.Args.Paths = []string{dir}
	c.Timeout = "1m"
	err := c.Execute(nil)
	if exitcode.Of(err) != exitcode.Failed {
		t.Fatalf("err = %v\n%s", err, out)
	}
	for _, want := range []string{
		"ok    lib/web_test.star:test_deploy_installs_then_restarts",
		"FAIL  lib/web_test.star:test_deploy_stops_on_a_failed_install\n      lib/web_test.star:17: assert.fails: lambda did not fail\n      print: before\n",
		"4 tests, 1 failed\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("want %q in:\n%s", want, out)
		}
	}
	// the course fixed: both pass; -run and -v
	if err := os.WriteFile(filepath.Join(dir, "web.star"), []byte(course("        if pkg.package(h, name = \"nginx\").changed:\n            service.restart(h, name = \"nginx\")\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	c = &Test{Verbose: true, Timeout: "1m", Run: "installs"}
	c.Args.Paths = []string{filepath.Join(dir, "lib", "web_test.star")}
	if err := c.Execute(nil); err != nil {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if !strings.Contains(out.String(), "web1  pkg.package  changed") || !strings.Contains(out.String(), "1 tests, 0 failed") {
		t.Errorf("-v -run:\n%s", out)
	}
	for _, bad := range []*Test{
		{Run: "nothing-matches", Timeout: "1m"},
		{Run: "(", Timeout: "1m"},
		{Timeout: "soon"},
		{Params: []string{"x"}, Timeout: "1m"},
	} {
		bad.Args.Paths = []string{dir}
		if err := bad.Execute(nil); exitcode.Of(err) != exitcode.Usage {
			t.Errorf("%+v: err = %v", bad, err)
		}
	}
	c = &Test{Timeout: "1m"}
	c.Args.Paths = []string{filepath.Join(dir, "missing")}
	if err := c.Execute(nil); exitcode.Of(err) != exitcode.Usage {
		t.Errorf("missing path: err = %v", err)
	}
}

// The scripts of showcases/ pass shellcheck, as the engine runs them.
func TestShowcaseScripts(t *testing.T) {
	bin, err := exec.LookPath("shellcheck")
	if err != nil {
		t.Skip("no shellcheck here: CI has it")
	}
	var all []string
	for _, depth := range []string{"*", "*/*"} {
		found, err := filepath.Glob("../../../showcases/" + depth + "/*.sh")
		if err != nil || len(found) == 0 {
			t.Fatalf("no scripts: %v", err)
		}
		all = append(all, found...)
	}
	for _, f := range all {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// what cmd.ensure adds, and srlib's set -e
		src := "set -eu\n" + string(text)
		if strings.Contains(src, "\napply() {") {
			src += "\ncheck \"$@\"\napply \"$@\"\n"
		}
		c := exec.Command(bin, "-s", "sh", "-")
		c.Stdin = strings.NewReader(src)
		if out, err := c.CombinedOutput(); err != nil {
			t.Errorf("%s: %s", f, out)
		}
	}
}

// The courses of showcases/ load, with the operations and arguments there are.
func TestShowcases(t *testing.T) {
	courses, err := filepath.Glob("../../../showcases/*/*.star")
	if err != nil || len(courses) == 0 {
		t.Fatalf("no courses: %v", err)
	}
	for _, p := range courses {
		if strings.HasPrefix(filepath.Base(p), "fleet") || strings.HasSuffix(p, "_test.star") {
			continue
		}
		capture(t)
		c := &Preflight{}
		c.Args.Course = p
		if err := c.Execute(nil); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	// and their tests pass
	tests, _ := filepath.Glob("../../../showcases/*/*_test.star")
	if len(tests) == 0 {
		t.Fatal("no showcase has tests")
	}
	for _, p := range tests {
		out := capture(t)
		c := &Test{Timeout: "1m"}
		c.Args.Paths = []string{p}
		if err := c.Execute(nil); err != nil {
			t.Errorf("%s: %v\n%s", p, err, out)
		}
	}
}

// Register a value during course execution, after FleetBuilt.
type lateSecret struct{ red *redact.Redactor }

func (s lateSecret) Write(e event.Event) error {
	if e.Type == event.Log {
		s.red.Add("late-value")
	}
	return nil
}
func (lateSecret) Close() error { return nil }

func TestLateSnapshot(t *testing.T) {
	fs := files()
	fs["fleet.star"] = `host("web", vars = {"note": "late-value"})`
	dir := project(t, fs)
	c := newRun(dir, filepath.Join(dir, "site.star"))
	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.override(cfg); err != nil {
		t.Fatal(err)
	}
	const id = "20261219T080000Z-abcdef"
	rec, err := logbook.Create(c.Dir, id)
	if err != nil {
		t.Fatal(err)
	}
	red := redact.New()
	bus := event.NewBus(id, red, time.Now, rec, lateSecret{red})
	file, entry := c.split()
	_, _, err = c.run(bus, red, rec, cfg, dir, id, file, entry, map[string]string{"who": "late-value"})
	if closeErr := bus.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"params.json", "fleet.json"} {
		data, err := os.ReadFile(filepath.Join(c.Dir, id, name))
		if err != nil || strings.Contains(string(data), "late-value") || !strings.Contains(string(data), "***") {
			t.Errorf("%s: expected masked late value, err=%v", name, err)
		}
	}
}

func TestSimulate(t *testing.T) {
	const site = `load("@op//local", "local")
def main(ctx):
    w = local.write(dest = ".state/x", content = "x\n")
    return w.changed
`
	dir := project(t, map[string]string{"site.star": site})
	out := capture(t)
	s := &Simulate{Apply: *newRun(dir, filepath.Join(dir, "site.star"))}
	s.Detailed = true
	if err := s.Execute(nil); exitcode.Of(err) != exitcode.Changed {
		t.Fatalf("simulate: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".state", "x")); !os.IsNotExist(err) {
		t.Fatalf("simulate wrote the file: %v", err)
	}
	if !strings.Contains(out.String(), `"mode":"check"`) {
		t.Errorf("no check mode in run.start:\n%s", out)
	}
	a := newRun(dir, filepath.Join(dir, "site.star"))
	a.Detailed = true
	if err := a.Execute(nil); exitcode.Of(err) != exitcode.Changed {
		t.Fatalf("apply: %v", err)
	}
	again := &Simulate{Apply: *newRun(dir, filepath.Join(dir, "site.star"))}
	again.Detailed = true
	if err := again.Execute(nil); err != nil {
		t.Fatalf("simulate after apply: %v", err)
	}
}
