package lang

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/dihedron/sidera/internal/event"
	"github.com/dihedron/sidera/internal/secret"
)

// evalIn evaluates expr in a course's main and returns what it gives.
func evalIn(t *testing.T, expr string, opts RunOptions) (starlark.Value, *recEvents, error) {
	t.Helper()
	return course(t, runCase{files: siteFiles("def main(ctx):\n    return " + expr + "\n"), opts: opts})
}

func TestRe(t *testing.T) {
	for expr, want := range map[string]string{
		`re.match("a(b)?c", "acx").text`:                                   `"ac"`,
		`re.match("a(b)?c", "acx").groups`:                                 `[None]`,
		`[re.match("a(b)?c", "abc").start, re.match("a(b)?c", "abc").end]`: `[0, 3]`,
		`re.match("b", "abc")`:                                             `None`,
		`re.search("b", "abc").start`:                                      `1`,
		`re.search("(?P<k>\\w+)=(?P<v>\\w+)?", "x a=").named`:              `{"k": "a"}`,
		`re.search("(?P<k>\\w+)=(?P<v>\\w+)", "x a=1").named`:              `{"k": "a", "v": "1"}`,
		`re.search("(?i)ABC", "xabc").text`:                                `"abc"`,
		`re.search("^b$", "a\nb")`:                                         `None`,
		`re.search("(?m)^b$", "a\nb").text`:                                `"b"`,
		`[m.text for m in re.find_all("\\d+", "a1b22c333")]`:               `["1", "22", "333"]`,
		`[m.text for m in re.find_all("\\d+", "a1b22c333", 2)]`:            `["1", "22"]`,
		`re.find_all("z", "abc")`:                                          `[]`,
		`re.split("x*", "abc")`:                                            `["a", "b", "c"]`,
		`re.split(",\\s*", "a, b,c")`:                                      `["a", "b", "c"]`,
		`re.split(",\\s*", "a, b,c", 2)`:                                   `["a", "b,c"]`,
		`re.sub("(\\w+)@(\\w+)", "${2}:$1", "u@h v@k")`:                    `"h:u k:v"`,
		`re.sub("(\\w+)@(\\w+)", "${2}:$1", "u@h v@k", 1)`:                 `"h:u v@k"`,
		`re.sub("(?P<user>\\w+)@\\w+", "${user} $$", "u@h")`:               `"u $"`,
		`re.sub("z", "y", "abc")`:                                          `"abc"`,
		`re.sub("", "-", "ab")`:                                            `"-a-b-"`,
		`re.escape("a.b*c")`:                                               `"a\\.b\\*c"`,
		`re.search(re.escape("1.2+"), "v1.2+x").text`:                      `"1.2+"`,
		`[m.text for m in re.find_all("(?P<port>\\d+)\\s", "1 22 x")][1:]`: `["22 "]`,
	} {
		v, _, err := evalIn(t, expr, RunOptions{})
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if v.String() != want {
			t.Errorf("%s = %s, want %s", expr, v, want)
		}
	}
	for expr, want := range map[string]string{
		`re.search("(", "x")`:                          "re.search: pattern does not compile: error parsing regexp: missing closing )",
		`re.search("a" * 4097, "x")`:                   "pattern of 4097 bytes, more than 4096",
		`re.search(secret("env:A"), "x")`:              "re.search: a secret cannot be matched",
		`re.match("x", secret("env:A"))`:               "re.match: a secret cannot be matched",
		`re.sub("x", secret("env:A"), "x")`:            "re.sub: a secret cannot be matched",
		`re.search(1, "x")`:                            "re.search: for parameter pattern: got int, want string",
		`re.find_all("x", "x", 1.5)`:                   "for parameter n: got float, want int",
		`re.search("a", "a" * (16 * 1024 * 1024 + 1))`: "text of 16777217 bytes, more than 16777216",
	} {
		_, _, err := evalIn(t, expr, RunOptions{})
		wantErr(t, err, want)
	}
}

// Each call counts against the step budget by the size of its text.
func TestReSteps(t *testing.T) {
	_, _, err := evalIn(t, `re.search("z", "a" * 1000000)`, RunOptions{MaxSteps: 10_000})
	wantErr(t, err, "step budget exhausted (10000 steps)")
	if _, _, err := evalIn(t, `re.search("z", "a" * 1000000)`, RunOptions{MaxSteps: 20_000}); err != nil {
		t.Fatal(err)
	}
	// a loop over a big text ends: the budget, not the loop, stops it
	_, _, err = evalIn(t, `[re.search("z", "a" * 100000) for i in range(1000000)]`, RunOptions{MaxSteps: 100_000})
	wantErr(t, err, "step budget exhausted")
	thr := &starlark.Thread{}
	before := thr.ExecutionSteps()
	if err := chargeText(thr, strings.Repeat("a", 64*1024)); err != nil || thr.ExecutionSteps()-before != 1025 {
		t.Fatalf("charge %d, %v", thr.ExecutionSteps()-before, err)
	}
}

func TestReUnknown(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "r1")
	u := r.unknown("lxd.instance(vm1).out.address")
	thr := &starlark.Thread{}
	thr.SetLocal(localRuntime, r)
	env := starlark.StringDict{"u": u, "re": reModule(), "secret": starlark.NewBuiltin("secret", builtinSecret)}
	for _, expr := range []string{
		`re.search("a", u)`, `re.search(u, "a")`, `re.match("a", "x" + u)`, `re.find_all("a", u)`,
		`re.split("a", u)`, `re.sub("a", u, "a")`, `re.escape(u)`,
	} {
		v, err := starlark.EvalOptions(fileOptions, thr, "t.star", expr, env)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if origins := r.unknownsIn(v); len(origins) != 1 || origins[0] != "lxd.instance(vm1).out.address" {
			t.Errorf("%s: origins %v of %s", expr, origins, v)
		}
	}
	// a secret is refused even next to an Unknown
	if _, err := starlark.EvalOptions(fileOptions, thr, "t.star", `re.search(u, secret("env:A"))`, env); err == nil || !strings.Contains(err.Error(), "secret") {
		t.Fatalf("secret with an Unknown: %v", err)
	}
	if r.trapped() != "" {
		t.Errorf("trapped: %s", r.trapped())
	}
}

// The cache never changes a result, and holds at most maxPatterns.
func TestRePatternCache(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	for round := 0; round < 2; round++ {
		for i := 0; i < 2000; i++ {
			p := fmt.Sprintf("a%db", i%1500)
			re, err := r.pattern(p)
			if err != nil {
				t.Fatal(err)
			}
			if re.String() != p {
				t.Fatalf("pattern %s gave %s", p, re)
			}
		}
	}
	if n := r.patterns.Len(); n != maxPatterns {
		t.Fatalf("cache holds %d", n)
	}
	// outside a run, no cache
	if _, err := compilePattern(nil, "a+"); err != nil {
		t.Fatal(err)
	}
}

func TestYAMLEncode(t *testing.T) {
	for expr, want := range map[string]string{
		`yaml.encode({"b": 1, "a": [True, None, 2.5, "x"]})`:       "\"a:\\n  - true\\n  - null\\n  - 2.5\\n  - x\\nb: 1\\n\"",
		`yaml.encode({"a": {"c": 1}}, indent = 4)`:                 "\"a:\\n    c: 1\\n\"",
		`yaml.encode(["yes", "1.0", "null", "~", "-x", "08", ""])`: `"- \"yes\"\n- \"1.0\"\n- \"null\"\n- \"~\"\n- -x\n- \"08\"\n- \"\"\n"`,
		`yaml.encode("a\nb\n")`:                                    `"|\n  a\n  b\n"`,
		`yaml.encode(1.0)`:                                         `"1.0\n"`,
		`yaml.encode(struct(z = 1, a = "s"))`:                      `"a: s\nz: 1\n"`,
		`yaml.encode([])`:                                          `"[]\n"`,
		`yaml.encode({})`:                                          `"{}\n"`,
		`yaml.decode(yaml.encode({"k": ["yes", 1.0, 1, "1", "a: b", "#c"]})) == {"k": ["yes", 1.0, 1, "1", "a: b", "#c"]}`: `True`,
		`type(yaml.encode({"pw": secret("env:A")}))`: `"secret"`,
	} {
		v, _, err := evalIn(t, expr, RunOptions{})
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if v.String() != want {
			t.Errorf("%s = %s, want %s", expr, v, want)
		}
	}
	for expr, want := range map[string]string{
		`yaml.encode({1: "a"})`:                      "yaml.encode: dict key 1 is not a string",
		`yaml.encode(float("nan"))`:                  "has no plain value",
		`yaml.encode(len)`:                           "cannot use a value of type builtin_function_or_method",
		`yaml.encode(1, indent = 3)`:                 "indent is 2 or 4",
		`yaml.encode(["x" * 1000] * 5000)`:           "larger than",
		`yaml.encode({"pw": secret("env:A")}) + "x"`: "unknown binary op",
	} {
		_, _, err := evalIn(t, expr, RunOptions{})
		wantErr(t, err, want)
	}
}

// A secret in the value gives a secret, rendered when an operation needs it.
func TestYAMLEncodeSecret(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.resolve = func(context.Context, secret.Ref) ([]byte, error) { return []byte("s3cr: et"), nil }
	var hidden []string
	r.protect = func(s string) { hidden = append(hidden, s) }
	thr := &starlark.Thread{}
	thr.SetLocal(localRuntime, r)
	env := starlark.StringDict{"yaml": programBuiltins()["yaml"], "secret": starlark.NewBuiltin("secret", builtinSecret)}
	v, err := starlark.EvalOptions(fileOptions, thr, "t.star", `yaml.encode({"user": "u", "pw": secret("env:PW")})`, env)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(*Secret)
	if !ok {
		t.Fatalf("v = %s", v)
	}
	out, err := r.reveal(context.Background(), s)
	if err != nil || string(out) != "pw: 's3cr: et'\nuser: u\n" {
		t.Fatalf("revealed %q, %v", out, err)
	}
	if len(hidden) != 2 || hidden[1] != string(out) {
		t.Fatalf("hidden %q", hidden)
	}
}

func TestYAMLEncodeUnknown(t *testing.T) {
	r := newRuntime(nil, nil, 0, nil)
	r.setMode("check", "r1")
	u := r.unknown("a.b(h).out.x")
	thr := &starlark.Thread{}
	thr.SetLocal(localRuntime, r)
	env := starlark.StringDict{"u": u, "yaml": programBuiltins()["yaml"], "format": formatModule()}
	for _, expr := range []string{`yaml.encode({"a": u})`, `yaml.encode(["x" + u])`, `format.table([[u]])`} {
		v, err := starlark.EvalOptions(fileOptions, thr, "t.star", expr, env)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if _, ok := v.(*unknownVal); !ok {
			t.Errorf("%s = %s, want an Unknown", expr, v)
		}
	}
}

func TestFormatTable(t *testing.T) {
	for expr, want := range map[string]string{
		`format.table([["web-01", "1.2"], ["db", None]], header = ["host", "version"])`: "\"host    version\\n------  -------\\nweb-01  1.2\\ndb\\n\"",
		`format.table([["a", 1], ["bbb", 22]], align = ["left", "right"])`:              "\"a     1\\nbbb  22\\n\"",
		`format.table([])`:                              `""`,
		`format.table([], header = ["a"])`:              "\"a\\n-\\n\"",
		`format.table([["日本", "x"], ["ab", "y"]])`:      "\"日本  x\\nab    y\\n\"",
		`format.table([["e\u0301", "x"], ["ab", "y"]])`: "\"e\u0301   x\\nab  y\\n\"",
		`format.table([(1, True)])`:                     "\"1  True\\n\"",
	} {
		v, _, err := evalIn(t, expr, RunOptions{})
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if v.String() != want {
			t.Errorf("%s = %s, want %s", expr, v, want)
		}
	}
	for expr, want := range map[string]string{
		`format.table([["a"], ["b", "c"]])`:               "format.table: row 1 has 2 cells, want 1",
		`format.table([["a"]], header = ["x", "y"])`:      "row 0 has 1 cells, want 2",
		`format.table([["a\nb"]])`:                        "row 0, column 0: a newline or a tab",
		`format.table([["a\tb"]])`:                        "a newline or a tab",
		`format.table([["a"]], align = ["center"])`:       `align: "center" is not "left" or "right"`,
		`format.table([["a"]], align = ["left", "left"])`: "align has 2 columns, want 1",
		`format.table([[secret("env:A")]])`:               "format.table: a secret cannot be shown",
		`format.table(["ab"])`:                            "row 0: got string, want list or tuple",
		`format.table([["x"]] * 10001)`:                   "10001 rows, more than 10000",
		`format.table([["x"] * 65])`:                      "65 columns, more than 64",
		`format.table([["x" * 1000] * 64] * 100)`:         "larger than",
	} {
		_, _, err := evalIn(t, expr, RunOptions{})
		wantErr(t, err, want)
	}
}

func TestLogStyle(t *testing.T) {
	src := `
def main(ctx):
    log.info("all good", style = "ok")
    log.warn("look", style = "em")
    log.info("plain")
`
	_, ev := mustRun(t, runCase{files: siteFiles(src)})
	logs := ev.of(event.Log)
	if len(logs) != 2 || logs[0].Attrs["style"] != "ok" || logs[1].Attrs["style"] != nil {
		t.Fatalf("logs %+v", logs)
	}
	if w := ev.of(event.Warn); len(w) != 1 || w[0].Attrs["style"] != "em" {
		t.Fatalf("warn %+v", w)
	}
	_, _, err := course(t, runCase{files: siteFiles("def main(ctx):\n    log.info(\"x\", style = \"red\")\n")})
	wantErr(t, err, `log.info: style "red" is not one of ok, warn, error, em`)
	_, _, err = course(t, runCase{files: siteFiles("def main(ctx):\n    log.info(\"x\", style = 1)\n")})
	wantErr(t, err, "log.info: style: got int, want string")
}

// The same value always gives the same text, and it decodes back to it.
func FuzzYAMLEncode(f *testing.F) {
	for _, s := range []string{"", "yes", "1.0", "a\nb", " a ", "#", "- x", "\x00", "a: b", "\u2028", "08", "0x1F", "\ufeff"} {
		f.Add(s, int64(1), 1.5)
	}
	f.Fuzz(func(t *testing.T, s string, i int64, x float64) {
		if !utf8.ValidString(s) || math.IsNaN(x) || math.IsInf(x, 0) {
			return
		}
		d := starlark.NewDict(3)
		_ = d.SetKey(starlark.String(s), starlark.NewList([]starlark.Value{starlark.String(s), starlark.MakeInt64(i), starlark.Float(x)}))
		_ = d.SetKey(starlark.String("k"), starlark.String(s+"\n"+s))
		v := starlark.Value(d)
		a, err := encodeYAMLValue(v, 2)
		if err != nil {
			return
		}
		b, err := encodeYAMLValue(v, 2)
		if err != nil || a != b {
			t.Fatalf("not deterministic: %q, %q, %v", a, b, err)
		}
		back, err := DecodeYAML([]byte(a))
		if err != nil {
			t.Fatalf("%q: %v", a, err)
		}
		bv, err := ToStarlark(back)
		if err != nil {
			t.Fatal(err)
		}
		if eq, err := starlark.Equal(bv, v); err != nil || !eq {
			t.Fatalf("round trip of %q: %s != %s", a, bv, v)
		}
	})
}

// No pattern or text panics, and results agree with regexp's.
func FuzzRe(f *testing.F) {
	for _, s := range [][2]string{{"a+", "baaa"}, {"(?P<x>.)", "xy"}, {"(", ""}, {"x*", "abc"}, {"\\pL+", "héllo"}} {
		f.Add(s[0], s[1], "$1")
	}
	m := reModule()
	f.Fuzz(func(t *testing.T, pattern, text, repl string) {
		thr := &starlark.Thread{}
		want, werr := regexp.Compile(pattern)
		for _, fn := range []string{"match", "search", "find_all", "split", "sub"} {
			args := starlark.Tuple{starlark.String(pattern), starlark.String(text)}
			if fn == "sub" {
				args = starlark.Tuple{starlark.String(pattern), starlark.String(repl), starlark.String(text)}
			}
			b, _ := m.Members[fn].(*starlark.Builtin)
			v, err := starlark.Call(thr, b, args, nil)
			if (err != nil) != (werr != nil || len(pattern) > maxPattern) {
				t.Fatalf("%s(%q): %v, regexp: %v", fn, pattern, err, werr)
			}
			if err != nil {
				continue
			}
			switch fn {
			case "search":
				loc := want.FindStringIndex(text)
				if (loc == nil) != (v == starlark.None) {
					t.Fatalf("search(%q, %q) = %s, regexp %v", pattern, text, v, loc)
				}
				if loc != nil {
					if s, _ := v.(*starlarkstruct.Struct).Attr("start"); s.String() != fmt.Sprint(loc[0]) {
						t.Fatalf("search(%q, %q) start %s, regexp %v", pattern, text, s, loc)
					}
				}
			case "find_all":
				if n := v.(*starlark.List).Len(); n != len(want.FindAllStringIndex(text, -1)) {
					t.Fatalf("find_all(%q, %q) gave %d", pattern, text, n)
				}
			case "split":
				if n := v.(*starlark.List).Len(); n != len(want.Split(text, -1)) {
					t.Fatalf("split(%q, %q) gave %d", pattern, text, n)
				}
			case "sub":
				if s := string(v.(starlark.String)); s != want.ReplaceAllString(text, repl) {
					t.Fatalf("sub(%q, %q, %q) = %q, regexp %q", pattern, repl, text, s, want.ReplaceAllString(text, repl))
				}
			}
		}
	})
}

// No cells panic, and every line of a table without empty cells has the
// same display width.
func FuzzTable(f *testing.F) {
	f.Add("a", "日本", "e\u0301")
	f.Add("", "x", "\x1b[31m")
	f.Fuzz(func(t *testing.T, a, b, c string) {
		rows := starlark.NewList([]starlark.Value{
			starlark.NewList([]starlark.Value{starlark.String(a), starlark.String(b)}),
			starlark.NewList([]starlark.Value{starlark.String(c), starlark.String(a)}),
		})
		out, err := table(rows, nil, nil)
		if err != nil || a == "" || b == "" || c == "" || !utf8.ValidString(a+b+c) {
			return
		}
		lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
		if len(lines) != 2 {
			t.Fatalf("%q: %d lines", out, len(lines))
		}
		// the last column is not padded: the first one is as wide on both lines
		if displayWidth(lines[0])-displayWidth(b) != displayWidth(lines[1])-displayWidth(a) {
			t.Fatalf("%q: columns not aligned", out)
		}
	})
}

func BenchmarkReSearch(b *testing.B) {
	text := starlark.String(strings.Repeat("x", 1<<20) + "needle")
	m := reModule()
	search := m.Members["search"].(*starlark.Builtin)
	b.Run("cached", func(b *testing.B) {
		r := newRuntime(nil, nil, 0, nil)
		thr := &starlark.Thread{}
		thr.SetLocal(localRuntime, r)
		for b.Loop() {
			if _, err := starlark.Call(thr, search, starlark.Tuple{starlark.String("ne+dle"), text}, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("compiled", func(b *testing.B) {
		thr := &starlark.Thread{}
		for b.Loop() {
			if _, err := starlark.Call(thr, search, starlark.Tuple{starlark.String("ne+dle"), text}, nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func BenchmarkYAMLEncode(b *testing.B) {
	items := make([]starlark.Value, 10000)
	for i := range items {
		d := starlark.NewDict(2)
		_ = d.SetKey(starlark.String("name"), starlark.String(fmt.Sprintf("host-%d", i)))
		_ = d.SetKey(starlark.String("vars"), starlark.NewList([]starlark.Value{starlark.String("yes"), starlark.MakeInt(i)}))
		items[i] = d
	}
	v := starlark.NewList(items)
	for b.Loop() {
		if _, err := encodeYAMLValue(v, 2); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTable(b *testing.B) {
	rows := make([]starlark.Value, 10000)
	for i := range rows {
		rows[i] = starlark.Tuple{starlark.String(fmt.Sprintf("host-%d", i)), starlark.MakeInt(i), starlark.String("ok")}
	}
	l := starlark.NewList(rows)
	for b.Loop() {
		if _, err := table(l, nil, nil); err != nil {
			b.Fatal(err)
		}
	}
}
