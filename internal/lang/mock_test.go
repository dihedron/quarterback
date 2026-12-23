package lang

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	pluginv1 "github.com/dihedron/sidera/pkg/plugin/v1"
)

// noCall is a provider whose operations a test must never reach.
type noCall struct {
	fake
	t *testing.T
}

func (p noCall) Call(context.Context, Scope, bool, *pluginv1.CallRequest) (*pluginv1.CallResponse, error) {
	p.t.Error("a test reached a plugin")
	return &pluginv1.CallResponse{}, nil
}

func (p noCall) Connect(context.Context, *pluginv1.ConnectRequest) error {
	p.t.Error("a test connected an endpoint")
	return nil
}

func mockRegistry(t *testing.T) *Registry {
	t.Helper()
	text := typ(pluginv1.Kind_KIND_STRING)
	target, local := pluginv1.OperationKind_OPERATION_KIND_TARGET, pluginv1.OperationKind_OPERATION_KIND_LOCAL
	reg, err := NewRegistry(noCall{fake{&pluginv1.Manifest{Name: "p", Operations: []*pluginv1.Operation{
		{Namespace: "t", Name: "pkg", Kind: target, Idempotent: true,
			Input: &pluginv1.Schema{Fields: []*pluginv1.Field{{Name: "name", Type: text, Required: true}, {Name: "state", Type: text, Default: str("present")}}},
			Output: &pluginv1.Schema{Fields: []*pluginv1.Field{
				{Name: "version", Type: text},
				{Name: "n", Type: typ(pluginv1.Kind_KIND_INT)},
				{Name: "ok", Type: typ(pluginv1.Kind_KIND_BOOL)},
				{Name: "f", Type: typ(pluginv1.Kind_KIND_FLOAT)},
				{Name: "b", Type: typ(pluginv1.Kind_KIND_BYTES)},
				{Name: "d", Type: typ(pluginv1.Kind_KIND_DURATION)},
				{Name: "l", Type: &pluginv1.Type{Kind: pluginv1.Kind_KIND_LIST, Elem: text}},
				{Name: "m", Type: &pluginv1.Type{Kind: pluginv1.Kind_KIND_MAP, Elem: text}},
				{Name: "o", Type: &pluginv1.Type{Kind: pluginv1.Kind_KIND_OPTIONAL, Elem: text}},
				{Name: "e", Type: &pluginv1.Type{Kind: pluginv1.Kind_KIND_ENUM, Values: []string{"x", "y"}}},
				{Name: "r", Type: &pluginv1.Type{Kind: pluginv1.Kind_KIND_RECORD, Record: &pluginv1.Schema{Fields: []*pluginv1.Field{{Name: "a", Type: text}}}}},
				{Name: "s", Type: typ(pluginv1.Kind_KIND_SECRET)},
			}}},
		{Namespace: "t", Name: "restart", Kind: target},
		{Namespace: "t", Name: "loc", Kind: local},
		{Namespace: "a", Name: "connect", Kind: pluginv1.OperationKind_OPERATION_KIND_CONNECT},
		{Namespace: "a", Name: "get", Kind: pluginv1.OperationKind_OPERATION_KIND_API},
	}}}, t})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

const mockLib = `load("@op//t", "t")

def deploy(ctx, hosts):
    for h in hosts:
        r = t.pkg(h, name = "nginx")
        if r.changed:
            t.restart(h)
    return r.out.version
`

// runTest runs one test of site_test.star in test mode.
func runTest(t *testing.T, src, name string) error {
	t.Helper()
	reg := mockRegistry(t)
	dir := project(t, map[string]string{"lib.star": mockLib, "site_test.star": "load(\"@op//t\", \"t\")\nload(\"@op//a\", \"a\")\nload(\"//lib.star\", \"deploy\")\n\n" + src})
	l, err := NewLoader(LoaderOptions{Root: dir, Ops: reg.Ops})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	p, err := Load(l, filepath.Join(dir, "site_test.star"), name)
	if err != nil {
		return err
	}
	_, err = p.Run(context.Background(), RunOptions{RunID: "test", Mode: TestMode, Now: TestNow, Registry: reg})
	return err
}

func TestMocks(t *testing.T) {
	for src, want := range map[string]string{
		// what passes
		`def test_x(ctx):
    mock.op("t.pkg", returns = {"version": "1.2"}, changed = True)
    mock.op("t.restart")
    assert.eq(deploy(ctx, [host("w1"), host("w2")]), "1.2")
    assert.eq(len(mock.calls("t.pkg")), 2)
    c = mock.calls("t.restart")[0]
    assert.eq(c.host, "w1")
    assert.eq(mock.calls("t.pkg")[0].args, {"name": "nginx", "state": "present"})
    assert.eq(c.options["_become"], None)
    assert.eq(ctx.mode, "test")
    assert.eq(ctx.now, "2000-01-01T00:00:00Z")
`: "",
		`def test_x(ctx):
    mock.op("t.pkg")
    deploy(ctx, [host("w1")])
    assert.eq(mock.calls("t.restart"), [])
    r = t.pkg(host("w1"), name = "x").out
    assert.eq([r.version, r.n, r.ok, r.f, r.b, r.l, r.m, r.o, r.e, r.r.a], ["", 0, False, 0.0, b"", [], {}, None, "x", ""])
    assert.ne(r.d, "")
    assert.true(r.s != None)
    assert.contains([1, 2], 2)
`: "",
		`def test_x(ctx):
    mock.op("t.pkg", answer = lambda c: {"returns": {"version": c.host}, "changed": c.host == "w2", "diff": "d", "message": ""})
    mock.op("t.restart")
    assert.eq(deploy(ctx, [host("w1"), host("w2")]), "w2")
    assert.eq(len(mock.calls("t.restart")), 1)
`: "",
		`def test_x(ctx):
    mock.op("t.pkg", fails = "precondition", message = "no repository")
    assert.fails(lambda: deploy(ctx, [host("w1")]), "no repository")
    r = attempt(t.pkg, host("w1"), name = "x")
    assert.eq([r.ok, r.error.kind], [False, "precondition"])
`: "",
		`def test_x(ctx):
    mock.op("t.pkg", answer = lambda c: {"fails": "unreachable"})
    assert.fails(lambda: t.pkg(host("w1"), name = "x"))
`: "",
		`def test_x(ctx):
    mock.op("t.loc")
    mock.op("t.loc", fails = "x")
    assert.fails(lambda: t.loc())
`: "",
		`def test_x(ctx):
    mock.op("a.get")
    a.get(a.connect(), _name = "n")
    mock.op("a.connect", fails = "denied", message = "no")
    assert.fails(lambda: a.get(a.connect()), "endpoint a: no")
    assert.eq(mock.calls("a.get")[0].endpoint, "a")
`: "",
		// what fails
		"def test_x(ctx):\n    assert.eq(1, 2)\n":                                                               "site_test.star:6: assert.eq: got 1, want 2",
		"def test_x(ctx):\n    assert.eq(1, 2, msg = \"why\")\n":                                                "got 1, want 2: why",
		"def test_x(ctx):\n    assert.ne(1, 1)\n":                                                               "assert.ne: got 1, want anything else",
		"def test_x(ctx):\n    assert.true(0)\n":                                                                "assert.true: got 0",
		"def test_x(ctx):\n    assert.contains([1], 2)\n":                                                       "assert.contains: 2 not in [1]",
		"def test_x(ctx):\n    assert.contains(1, 2)\n":                                                         "assert.contains: unknown binary op",
		"def test_x(ctx):\n    assert.eq(1, \"a\") \n":                                                          "got 1, want \"a\"",
		"def test_x(ctx):\n    assert.fails(lambda: 1)\n":                                                       "assert.fails: lambda did not fail",
		"def test_x(ctx):\n    assert.fails(lambda: fail(\"x\"), \"y\")\n":                                      "the error \"x\" does not contain \"y\"",
		"def test_x(ctx):\n    deploy(ctx, [host(\"w1\")])\n":                                                   "no mock for t.pkg (lib.star:5:18)",
		"def test_x(ctx):\n    attempt(t.pkg, host(\"w1\"), name = \"x\")\n":                                    "no mock for t.pkg",
		"def test_x(ctx):\n    mock.op(\"t.nope\")\n":                                                           "mock.op: no operation t.nope",
		"def test_x(ctx):\n    mock.calls(\"t.nope\")\n":                                                        "mock.calls: no operation t.nope",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", returns = {\"version\": 1})\n":                                "mock.op: t.pkg: returns.version: want string, got int",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", returns = {\"bogus\": 1})\n":                                  "unknown field bogus",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", returns = {1: 1})\n":                                          "returns: want string keys",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", returns = [])\n":                                              "returns: want a dict",
		"def test_x(ctx):\n    mock.op(\"t.restart\", returns = {\"a\": 1})\n":                                  "the operation has no output",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", fails = \"a b\")\n":                                           "is not an error kind",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", fails = 1)\n":                                                 "fails: want an error kind",
		"def test_x(ctx):\n    mock.op(\"t.pkg\", answer = 1)\n":                                                "answer: want a function",
		"def test_x(ctx):\n    mock.op(\"t.loc\", answer = lambda c: 1)\n    t.loc()\n":                         "answer: want a dict, got int",
		"def test_x(ctx):\n    mock.op(\"t.loc\", answer = lambda c: {\"x\": 1})\n    t.loc()\n":                "unknown key \"x\"",
		"def test_x(ctx):\n    mock.op(\"t.loc\", answer = lambda c: {\"changed\": 1})\n    t.loc()\n":          `"changed": wrong type int`,
		"def test_x(ctx):\n    mock.op(\"t.loc\", answer = lambda c: {\"returns\": {\"a\": 1}})\n    t.loc()\n": "the operation has no output",
		"def test_x(ctx):\n    mock.op(\"t.loc\", answer = lambda c: fail(\"boom\"))\n    t.loc()\n":            "answer: ",
	} {
		err := runTest(t, src, "test_x")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s\nerr = %v\nwant %q", src, err, want)
		}
	}
}

// mock and assert are for test files, and for tests while they run.
func TestMocksOutsideTests(t *testing.T) {
	_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    mock.op(\"t.pkg\")\n")})
	wantErr(t, err, "undefined: mock")
	if err := runTest(t, "mock.op(\"t.pkg\")\ndef test_x(ctx):\n    pass\n", "test_x"); err == nil || !strings.Contains(err.Error(), "only inside a test") {
		t.Errorf("err = %v", err)
	}
	// an apply of a test file's function still reaches no mock
	reg := mockRegistry(t)
	dir := project(t, map[string]string{"site_test.star": "def test_x(ctx):\n    mock.calls(\"t.pkg\")\n"})
	l, _ := NewLoader(LoaderOptions{Root: dir, Ops: reg.Ops})
	defer func() { _ = l.Close() }()
	p, err := Load(l, filepath.Join(dir, "site_test.star"), "test_x")
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.Run(context.Background(), RunOptions{RunID: "r", Registry: reg})
	wantErr(t, err, "only inside a test")
}

func TestTestsOfAFile(t *testing.T) {
	dir := project(t, map[string]string{
		"a_test.star":   "def test_b(ctx):\n    pass\n\ndef test_a(ctx):\n    pass\n\ndef test_two(a, b):\n    pass\n\ndef helper(ctx):\n    pass\n\ntest_alias = test_a\n",
		"a.star":        "x = 1\n",
		"bad_test.star": "x = \n",
	})
	l, err := NewLoader(LoaderOptions{Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	names, err := Tests(l, filepath.Join(dir, "a_test.star"))
	if err != nil || strings.Join(names, ",") != "test_b,test_a" {
		t.Fatalf("tests = %v, %v", names, err)
	}
	if _, err := Tests(l, filepath.Join(dir, "a.star")); err == nil {
		t.Error("not a test file")
	}
	if _, err := Tests(l, filepath.Join(dir, "bad_test.star")); err == nil {
		t.Error("a syntax error")
	}
	if _, err := Tests(l, "/elsewhere/x_test.star"); err == nil {
		t.Error("outside the project")
	}
}
