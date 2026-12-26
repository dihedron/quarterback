package module

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/lang"
	"github.com/dihedron/sidera/internal/plugin"
)

func TestRelock(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{
		"app/a.star": "REQUIRES = requires(sidera = \"[0.1.0,)\")\nload(\"//lib/b.star\", \"b\")\nload(\"@op//lxd\", \"lxd\")\nload(\"@op//std\", \"cmd\")\na = b\n",
		"lib/b.star": "b = 1\n",
		"lib/c.star": "REQUIRES = requires(sidera = \"[0.1.0,)\")\nload(\"//lib/b.star\", \"b\")\n",
	})
	r.git("tag", "v1")
	root := t.TempDir()
	write := func(name, src string) {
		p := filepath.Join(root, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("site.star", "load(\"@git//"+testRepo+":app/a.star@v1\", \"a\")\n")
	write("vendor/x.star", "load(\"@git//"+testRepo+":app/a.star@nope\", \"a\")\n") // not scanned
	write(".hidden/x.star", "load(\"@git//"+testRepo+":app/a.star@nope\", \"a\")\n")
	ctx := context.Background()
	relock := func(o LockOptions) (string, string, error) {
		t.Helper()
		s, err := Open(root, &config.Config{}, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		g := s.Fetcher.(*Git)
		g.URLs, g.AllowFile = map[string]string{testRepo: r.url()}, true
		var out, warn bytes.Buffer
		o.Out, o.Warn = &out, &warn
		o.Versions.PluginOf = func(ns string) string { return map[string]string{"std": "std"}[ns] }
		err = s.Relock(ctx, o)
		return out.String(), warn.String(), err
	}
	out, warn, err := relock(LockOptions{})
	if err != nil || !strings.HasPrefix(out, "pinned "+testRepo+" v1 ") || warn != "warning: "+testRepo+"@v1 is not a version: the ranges of versions do not apply to it\n"+testRepo+":app/a.star needs @op//lxd: sidera plugin install lxd@VERSION\n" {
		t.Fatalf("first lock: %q %q %v", out, warn, err)
	}
	l, err := plugin.ReadLock(root)
	if err != nil || len(l.Modules) != 1 {
		t.Fatalf("lock %+v, %v", l, err)
	}
	first := l.Modules[0]
	if out, _, err := relock(LockOptions{}); err != nil || out != "" {
		t.Errorf("lock again: %q %v", out, err)
	}

	// A tag moved upstream changes nothing until --update.
	r.commit(map[string]string{"lib/b.star": "b = 2\n"})
	r.git("tag", "-f", "v1")
	if out, _, _ := relock(LockOptions{}); out != "" {
		t.Errorf("moved tag without --update: %q", out)
	}
	if _, _, err := relock(LockOptions{Update: true, Repos: []string{"example.com/o/other"}}); err == nil || !strings.Contains(err.Error(), "no label of the project loads it") {
		t.Errorf("update of an unknown repo: %v", err)
	}
	out, _, err = relock(LockOptions{Update: true, Repos: []string{testRepo}})
	if err != nil || !strings.HasPrefix(out, testRepo+" v1: "+first.Commit[:12]+" -> ") {
		t.Errorf("update: %q %v", out, err)
	}

	// A branch is pinned with a warning; --prune drops what no label uses.
	write("site.star", "load(\"@git//"+testRepo+":lib/c.star@main\", \"b\")\n")
	out, warn, err = relock(LockOptions{Prune: true})
	if err != nil || !strings.Contains(out, "pinned "+testRepo+" main ") || !strings.Contains(out, "unpinned "+testRepo+" v1\n") || !strings.Contains(warn, "is a branch") {
		t.Errorf("branch and prune: %q %q %v", out, warn, err)
	}

	// Vendoring, and pruning what the lock no longer pins.
	s, err := Open(root, &config.Config{}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Vendor(ctx, s.Lock.Modules[0]); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(root, Rel(VendorDir, first))
	_ = os.MkdirAll(stale, 0o755)
	var b bytes.Buffer
	if err := s.Prune(&b); err != nil || b.String() != "removed "+Rel(VendorDir, first)+"\n" {
		t.Errorf("prune: %q %v", b.String(), err)
	}
	if _, err := os.Stat(filepath.Join(root, Rel(VendorDir, s.Lock.Modules[0]))); err != nil {
		t.Errorf("pinned copy removed: %v", err)
	}

	// Labels that do not parse, and files that do not, stop the lock.
	write("bad.star", "load(\"@git//"+testRepo+":x.py@v1\", \"a\")\n")
	if _, _, err := relock(LockOptions{}); err == nil || !strings.Contains(err.Error(), "bad.star") {
		t.Errorf("bad label: %v", err)
	}
	write("bad.star", "load(\n")
	if _, _, err := relock(LockOptions{}); err == nil {
		t.Error("bad file")
	}
}

// A module that does not fit is not pinned (.specs/sidera-versions.md §4).
func TestRelockVersions(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{
		"a.star":    "load(\"@op//lxd\", \"lxd\")\nload(\"//b.star\", \"b\")\nREQUIRES = requires(sidera = \"[0.1.0,)\", plugins = {\"lxd\": \"[0.4.0,)\"})\na = 1\n",
		"b.star":    "b = 1\n",
		"none.star": "a = 1\n",
	})
	r.git("tag", "v1.0.0")
	for name, c := range map[string]struct{ src, lxd, want string }{
		"fits":              {"load(\"@git//%:a.star@v1.0.0\", \"a\")\nREQUIRES = requires(modules = {\"%\": \"[1.0.0,)\"})\n", "0.4.1", ""},
		"no plugin yet":     {"load(\"@git//%:a.star@v1.0.0\", \"a\")\n", "", ""},
		"old plugin":        {"load(\"@git//%:a.star@v1.0.0\", \"a\")\n", "0.3.0", "%:a.star@v1.0.0 needs plugin lxd [0.4.0,): sidera.lock has 0.3.0"},
		"module's range":    {"load(\"@git//%:a.star@v1.0.0\", \"a\")\nREQUIRES = requires(modules = {\"%\": \"[1.1.0,)\"})\n", "0.4.0", "site.star needs % [1.1.0,): it loads v1.0.0"},
		"says nothing":      {"load(\"@git//%:none.star@v1.0.0\", \"a\")\n", "", "%:none.star@v1.0.0 does not say which versions of sidera"},
		"reached by // too": {"load(\"@git//%:a.star@v1.0.0\", \"a\")\nload(\"@git//%:b.star@v1.0.0\", \"b\")\n", "0.4.0", "%:b.star@v1.0.0 does not say which versions of sidera"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "site.star"), []byte(strings.ReplaceAll(c.src, "%", testRepo)), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := Open(root, &config.Config{}, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			g := s.Fetcher.(*Git)
			g.URLs, g.AllowFile = map[string]string{testRepo: r.url()}, true
			var out, warn bytes.Buffer
			o := LockOptions{Out: &out, Warn: &warn, Versions: lang.Versions{Plugins: map[string]string{}, PluginOf: func(string) string { return "" }}}
			if c.lxd != "" {
				o.Versions.Plugins["lxd"], o.Versions.PluginOf = c.lxd, func(string) string { return "lxd" }
			}
			err = s.Relock(t.Context(), o)
			if c.want == "" {
				if err != nil || !strings.HasPrefix(out.String(), "pinned ") {
					t.Fatalf("%q, %v", out.String(), err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), strings.ReplaceAll(c.want, "%", testRepo)) || out.Len() != 0 {
				t.Errorf("%q, %v, want %s", out.String(), err, c.want)
			}
			if _, err := os.Stat(filepath.Join(root, plugin.Lockfile)); err == nil {
				t.Error("the lockfile was written")
			}
		})
	}
}
