package module

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/dihedron/sidera/internal/plugin"
)

func TestStore(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"a.star": "x = 1\n", "run.sh": "#!/bin/sh\n"})
	r.git("tag", "v1")
	ctx := context.Background()
	root := t.TempDir()
	s := &Store{Root: root, Lock: &plugin.Lock{Version: 1}, Fetcher: r.fetcher()}

	if _, err := s.Dir(ctx, testRepo, "v1"); err == nil || !strings.Contains(err.Error(), "not in sidera.lock: run sidera module lock") {
		t.Fatalf("unpinned: %v", err)
	}
	pin, branch, err := s.Pin(ctx, testRepo, "v1")
	if err != nil || branch {
		t.Fatal(err, branch)
	}
	if _, b, _ := s.Pin(ctx, testRepo, "main"); !b {
		t.Error("main is not a branch")
	}
	s.Lock.Modules = []plugin.ModulePin{pin}
	if st := s.State(pin); st != Cached {
		t.Errorf("state %s", st)
	}

	// A run in a fresh store uses the cache and checks it.
	fresh := func(offline bool) *Store {
		return &Store{Root: root, Lock: s.Lock, Fetcher: r.fetcher(), Offline: offline}
	}
	rel, err := fresh(true).Dir(ctx, testRepo, "v1")
	if err != nil || rel != ".sidera/modules/"+testRepo+"@"+pin.Commit {
		t.Fatalf("Dir = %s, %v", rel, err)
	}
	// One changed byte fails the check.
	a := filepath.Join(root, rel, "a.star")
	_ = os.Chmod(a, 0o644)
	_ = os.WriteFile(a, []byte("x = 2\n"), 0o444)
	if _, err := fresh(true).Dir(ctx, testRepo, "v1"); err == nil || !strings.Contains(err.Error(), "do not match sidera.lock") {
		t.Fatalf("changed cache: %v", err)
	}
	if st := fresh(true).State(pin); st != Mismatch {
		t.Errorf("state %s", st)
	}
	// Pinning again fetches afresh: the changed cache does not make the pin.
	if again, _, err := fresh(false).Pin(ctx, testRepo, "v1"); err != nil || again != pin {
		t.Fatalf("pin again %v, %v", again, err)
	}
	// A missing cache is fetched by the pinned commit, unless offline.
	if err := os.RemoveAll(filepath.Join(root, ".sidera")); err != nil {
		t.Fatal(err)
	}
	if st := fresh(true).State(pin); st != Missing {
		t.Errorf("state %s", st)
	}
	if _, err := fresh(true).Dir(ctx, testRepo, "v1"); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline miss: %v", err)
	}
	if _, err := fresh(false).Dir(ctx, testRepo, "v1"); err != nil {
		t.Fatal(err)
	}
	// A vendored copy wins over the cache, and is checked too.
	if err := fresh(false).Vendor(ctx, pin); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, ".sidera")); err != nil {
		t.Fatal(err)
	}
	if rel, err := fresh(true).Dir(ctx, testRepo, "v1"); err != nil || !strings.HasPrefix(rel, VendorDir+"/") {
		t.Fatalf("vendored Dir = %s, %v", rel, err)
	}
	if info, err := os.Stat(filepath.Join(root, Rel(VendorDir, pin), "run.sh")); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o555 {
		t.Errorf("vendored run.sh: %v %v", info, err)
	}
	if err := fresh(true).Vendor(ctx, pin); err != nil {
		t.Errorf("vendor again: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(root, VendorDir, ".gitattributes")); err != nil || string(b) != vendorAttributes {
		t.Errorf("vendor/modules/.gitattributes: %q, %v", b, err)
	}
	if st := fresh(true).State(pin); st != Vendored {
		t.Errorf("state %s", st)
	}
	bad := pin
	bad.SHA256 = strings.Repeat("0", 64)
	if _, err := (&Store{Root: root, Lock: &plugin.Lock{Modules: []plugin.ModulePin{bad}}, Offline: true}).Dir(ctx, testRepo, "v1"); err == nil {
		t.Error("vendored copy with another hash accepted")
	}
}
