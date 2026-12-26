package lang

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"go.starlark.net/starlark"

	"github.com/dihedron/sidera/internal/exitcode"
	"github.com/dihedron/sidera/pkg/metadata"
)

// version makes this sidera the release v for one test.
func version(t *testing.T, v string) {
	t.Helper()
	old := metadata.Version
	metadata.Version = v
	t.Cleanup(func() { metadata.Version = old })
}

func TestRequiresBuiltin(t *testing.T) {
	for src, want := range map[string]string{
		`requires(sidera = "[0.12.0,)", plugins = {"lxd": "[0.4.0,)"}, modules = {"github.com/o/lib": "[0.4.1,0.6.0)"})`: "",
		`requires(plugins = {"lxd": "[0.4.0,0.4.0]"})`:                                                                   "",
		`requires()`:                                    "nothing is required",
		`requires("[0.1.0,)")`:                          "by name",
		`requires(sidera = "")`:                         "empty range",
		`requires(sidera = "0.12.0")`:                   "want two versions between brackets",
		`requires(sidera = 1)`:                          "want string",
		`requires(sidera = "[2.0.0,1.0.0)")`:            "no version satisfies it",
		`requires(plugins = ["lxd"])`:                   "want dict",
		`requires(plugins = {"lxd": 4})`:                "both strings",
		`requires(plugins = {"L X": "[1.0.0,)"})`:       "is not the name of a plugin",
		`requires(plugins = {"std": "[1.0.0,)"})`:       "is not the name of a plugin",
		`requires(plugins = {"lxd": "^1.0.0"})`:         "lxd: invalid range",
		`requires(modules = {"lib": "[1.0.0,)"})`:       "invalid repository",
		`requires(sidera = "[1.0.0,)", python = "3")`:   "unexpected keyword argument",
		`requires(modules = {"github.com/o/lib": "x"})`: "github.com/o/lib: invalid range",
	} {
		v, err := starlark.EvalOptions(fileOptions, &starlark.Thread{}, "t", src, programBuiltins())
		switch {
		case want == "" && err != nil:
			t.Errorf("%s: %v", src, err)
		case want == "":
			v.Freeze()
			if _, err := v.Hash(); err == nil || !bool(v.Truth()) || !strings.HasPrefix(v.String(), "requires(") || v.Type() != "requires" {
				t.Errorf("%s: wrong value methods", src)
			}
		case err == nil || !strings.Contains(err.Error(), want):
			t.Errorf("%s: %v, want %q", src, err, want)
		}
	}
}

func TestReadRequires(t *testing.T) {
	r, err := ReadRequires("a.star", []byte("REQUIRES = requires(sidera = \"[0.12.0,)\", plugins = {\"lxd\": \"[0.4.0,)\"})\n"))
	if err != nil {
		t.Fatal(err)
	}
	if b, err := json.Marshal(r); err != nil || string(b) != `{"sidera":"[0.12.0,)","plugins":{"lxd":"[0.4.0,)"},"modules":{}}` {
		t.Errorf("json %s, %v", b, err)
	}
	if r, err := ReadRequires("a.star", []byte("x = 1\n")); r != nil || err != nil {
		t.Errorf("without: %v, %v", r, err)
	}
	for src, want := range map[string]string{
		"V = \"[1.0.0,)\"\nREQUIRES = requires(sidera = V)\n": "a.star:2:1: REQUIRES must be requires(...) of literals only",
		"REQUIRES = tools()\n":                                "of literals only",
		"\n\nREQUIRES = requires(sidera = \"new\")\n":         "a.star:3:1: requires: sidera: invalid range",
		"def f(:\n": "a.star:1",
		"REQUIRES = requires(sidera = \">=\" + str(1 << 9))\n": "of literals only",
	} {
		if _, err := ReadRequires("a.star", []byte(src)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", src, err, want)
		}
	}
}

// Each part that does not fit is reported, and all of them at once
// (.specs/sidera-versions.md §8).
func TestCheckVersions(t *testing.T) {
	const lib = "github.com/o/lib"
	v := Versions{Plugins: map[string]string{"lxd": "0.4.2", "vault": "0.1.0"}, PluginOf: func(ns string) string {
		return map[string]string{"cmd": stdPlugin, "lxd": "lxd", "vm": "lxd"}[ns]
	}}
	const module = "load(\"//in/own.star\", \"x\")\nREQUIRES = requires(sidera = \"[0.10.3,)\")\na = 1\n"
	for name, c := range map[string]struct {
		files map[string]string
		want  []string // every problem; none: it fits
	}{
		"fits": {files: map[string]string{
			"main.star": "load(\"@op//vm\", \"vm\")\nload(\"@op//cmd\", \"cmd\")\nload(\"//own.star\", \"x\")\nload(\"@git//" + lib + ":a.star@v1.2.0\", \"a\")\nREQUIRES = requires(sidera = \"[0.12.0,0.13.0)\", plugins = {\"lxd\": \"[0.4.0,)\"}, modules = {\"" + lib + "\": \"[1.2.0,)\"})\n",
			"own.star":  "x = 1\n",
		}},
		"says nothing": {files: map[string]string{"main.star": "x = 1\n"}, want: []string{"main.star does not say which versions of sidera it works with"}},
		"a test file":  {files: map[string]string{"main.star": "", "main_test.star": "load(\"@op//lxd\", \"lxd\")\nload(\"@git//" + lib + ":a.star@v1.2.0\", \"a\")\n"}},
		"old sidera":   {files: map[string]string{"main.star": "REQUIRES = requires(sidera = \"[0.12.1,)\")\n"}, want: []string{"main.star needs sidera [0.12.1,): this is 0.12.0"}},
		"undeclared": {files: map[string]string{
			"main.star": "load(\"//own.star\", \"x\")\nREQUIRES = requires(sidera = \"[0.12.0,)\")\n",
			"own.star":  "load(\"@op//vm\", \"vm\")\nload(\"@git//" + lib + ":a.star@v1.2.0\", \"a\")\n",
		}, want: []string{"own.star loads @op//vm and does not say which versions of plugin lxd it works with", "own.star loads " + lib + " at v1.2.0 and does not say which versions of it it works with"}},
		"no version to compare": {files: map[string]string{
			"main.star": "load(\"@git//" + lib + ":a.star@main\", \"a\")\nREQUIRES = requires(sidera = \"[0.12.0,)\")\n",
		}},
		"everything at once": {files: map[string]string{
			"main.star": "load(\"@git//" + lib + ":old.star@v1.2.0\", \"a\")\nREQUIRES = requires(sidera = \"[1.0.0,)\", plugins = {\"lxd\": \"(,0.4.0)\", \"sops\": \"[0.1.0,)\", \"vault\": \"[0.1.0,)\"}, modules = {\"" + lib + "\": \"[2.0.0,)\"})\n",
		}, want: []string{
			"main.star needs sidera [1.0.0,): this is 0.12.0",
			"main.star needs plugin lxd (,0.4.0): sidera.lock has 0.4.2",
			"main.star needs plugin sops [0.1.0,): sidera.lock has none",
			"main.star needs " + lib + " [2.0.0,): it loads v1.2.0",
			lib + ":old.star@v1.2.0 needs sidera (,0.11.0): this is 0.12.0",
			lib + ":bare.star@v1.2.0 loads @op//lxd and does not say",
		}},
		"loaded from outside": {files: map[string]string{
			"main.star": "load(\"@git//" + lib + ":old.star@main\", \"a\")\nload(\"@git//" + lib + ":in/own.star@main\", \"x\")\nREQUIRES = requires(sidera = \"[0.12.0,)\")\n",
		}, want: []string{lib + ":old.star@main needs sidera", lib + ":in/own.star@main does not say which versions of sidera", lib + ":bare.star@main loads"}},
		"a bad declaration": {files: map[string]string{"main.star": "REQUIRES = requires(sidera = \"12\")\n"}, want: []string{"main.star:1:1: requires: sidera: invalid range"}},
		"left to Load":      {files: map[string]string{"main.star": "load(\"//gone.star\", \"x\")\nload(\"//bad.star\", \"y\")\nload(\"@git//x\", \"z\")\nREQUIRES = requires(sidera = \"[0.12.0,)\")\n", "bad.star": "def (\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			version(t, "0.12.0")
			c.files["mod/a.star"], c.files["mod/in/own.star"] = module, "x = 1\n"
			c.files["mod/old.star"] = "load(\"//bare.star\", \"b\")\nREQUIRES = requires(sidera = \"(,0.11.0)\")\na = 1\n"
			c.files["mod/bare.star"] = "load(\"@op//lxd\", \"lxd\")\nb = 1\n"
			dir := project(t, c.files)
			l, err := NewLoader(LoaderOptions{Root: dir, Git: func(string, string) (string, error) { return "mod", nil }})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = l.Close() }()
			entry := []string{filepath.Join(dir, "main.star")}
			if _, ok := c.files["main_test.star"]; ok {
				entry[0] = filepath.Join(dir, "main_test.star")
			}
			err = l.CheckVersions(entry, v)
			if len(c.want) == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var in *Incompatible
			if !errors.As(err, &in) || exitcode.Of(err) != exitcode.Usage {
				t.Fatalf("err = %v", err)
			}
			if len(in.Problems) != len(c.want) {
				t.Errorf("%d problems, want %d:\n%v", len(in.Problems), len(c.want), err)
			}
			for i, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%d: no %q in\n%v", i, w, err)
				}
			}
			if len(l.Modules()) != 0 {
				t.Errorf("the check ran %v", l.Modules())
			}
		})
	}
}

func TestCheckVersionsErrors(t *testing.T) {
	dir := project(t, map[string]string{"main.star": "load(\"@git//github.com/o/lib:a.star@v1.0.0\", \"a\")\nREQUIRES = requires(sidera = \"[0.1.0,)\")\n"})
	l, err := NewLoader(LoaderOptions{Root: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	if err := l.CheckVersions([]string{filepath.Join(dir, "main.star")}, Versions{}); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("no Git: %v", err)
	}
	if err := l.CheckVersions([]string{filepath.Join(dir, "..", "x.star")}, Versions{}); err == nil || !strings.Contains(err.Error(), "outside the project") {
		t.Errorf("outside: %v", err)
	}
	boom := errors.New("boom")
	if err := JoinIncompatible(nil, incompatible([]string{"a"}), boom); !errors.Is(err, boom) {
		t.Errorf("another error: %v", err)
	}
	if err := (Versions{}).Check("a.star", []byte("def ("), true); err == nil {
		t.Error("a file that does not parse")
	}
}

func TestCheckPlugin(t *testing.T) {
	version(t, "0.12.0")
	for r, want := range map[string]string{
		"[0.12.0,)":        "",
		"[0.13.0,)":        "plugin lxd 0.4.2 needs sidera [0.13.0,): this is 0.12.0",
		"":                 "plugin lxd 0.4.2 does not say which versions of sidera it works with",
		"any\x1b[31mthing": "invalid range",
	} {
		err := CheckPlugin("lxd", "0.4.2", r)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: %v, want %q", r, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "\x1b") {
			t.Errorf("a control character reaches the terminal: %q", err)
		}
	}
	// a build without a version satisfies every range, but needs one
	version(t, "0.0.0")
	if err := CheckPlugin("lxd", "0.4.2", "[9.0.0,)"); err != nil || Released() {
		t.Errorf("a build without a version: %v", err)
	}
	if err := CheckPlugin("lxd", "0.4.2", ""); err == nil {
		t.Error("no range, and a build without a version")
	}
}

// Preflight finds what is declared and not loaded.
func TestLintRequires(t *testing.T) {
	reg := toolsRegistry(t)
	reg.backends = map[string]string{"vault": "vault"}
	dir := project(t, map[string]string{
		"main.star": "REQUIRES = requires(sidera = \"[0.1.0,)\", plugins = {\"lxd\": \"[0.4.0,)\", \"vault\": \"[0.1.0,)\"}, modules = {\"github.com/o/lib\": \"[1.0.0,)\"})\n\ndef main(ctx):\n    pass\n",
		"var.star":  "V = {}\nREQUIRES = requires(plugins = V)\n\ndef main(ctx):\n    pass\n",
	})
	for file, want := range map[string]string{
		"main.star": "main.star:1:1: REQUIRES names plugin lxd, and the file loads nothing of it\nmain.star:1:1: REQUIRES names github.com/o/lib, and the file loads nothing from it",
		"var.star":  "var.star:2:1: REQUIRES must be requires(...) of literals only, so that it reads as written",
	} {
		l, err := NewLoader(LoaderOptions{Root: dir, Ops: reg.Ops})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = Lint(l, filepath.Join(dir, file), "", reg); err == nil || err.Error() != want {
			t.Errorf("%s: got\n%v\nwant\n%s", file, err, want)
		}
		_ = l.Close()
	}
}
