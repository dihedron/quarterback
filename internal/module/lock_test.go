package module

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/plugin"
)

func TestRelock(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{
		"app/a.star": "load(\"//lib/b.star\", \"b\")\nload(\"@op//lxd\", \"lxd\")\nload(\"@op//std\", \"cmd\")\na = b\n",
		"lib/b.star": "b = 1\n",
		"lib/c.star": "load(\"//lib/b.star\", \"b\")\n",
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
		o.Provides = func(ns string) bool { return ns == "std" }
		err = s.Relock(ctx, o)
		return out.String(), warn.String(), err
	}
	out, warn, err := relock(LockOptions{})
	if err != nil || !strings.HasPrefix(out, "pinned "+testRepo+" v1 ") || warn != testRepo+":app/a.star needs @op//lxd: sidera plugin install lxd@VERSION\n" {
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
