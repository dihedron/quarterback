package module

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

type entry struct {
	name string
	typ  byte
	mode int64
	body string
	size int64 // when not len(body)
}

func archive(t testing.TB, es ...entry) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, e := range es {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: e.mode, Size: int64(len(e.body)), Format: tar.FormatPAX}
		if e.size != 0 {
			h.Size = e.size
		}
		if e.typ == tar.TypeDir || e.typ == tar.TypeSymlink {
			h.Size = 0
			h.Linkname = e.body
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg {
			if _, err := w.Write([]byte(e.body)); err != nil && e.size == 0 {
				t.Fatal(err)
			}
		}
	}
	_ = w.Close()
	return &b
}

func TestUnpack(t *testing.T) {
	dir := t.TempDir()
	a := archive(t,
		entry{name: "pax_global_header", typ: tar.TypeXGlobalHeader},
		entry{name: "lib/", typ: tar.TypeDir, mode: 0o755},
		entry{name: "lib/a.star", typ: tar.TypeReg, mode: 0o644, body: "x = 1\n"},
		entry{name: "run.sh", typ: tar.TypeReg, mode: 0o755, body: "echo\n"},
		entry{name: "deep/er/b.txt", typ: tar.TypeReg, mode: 0o644, body: "b"},
	)
	if err := Unpack(a, dir); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{"lib/a.star": 0o444, "run.sh": 0o555, "deep/er/b.txt": 0o444} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", name, info, err)
		}
	}
	h1, err := Hash(dir)
	if err != nil {
		t.Fatal(err)
	}
	// The same files elsewhere, written by hand, give the same hash.
	other := t.TempDir()
	for name, body := range map[string]string{"lib/a.star": "x = 1\n", "run.sh": "echo\n", "deep/er/b.txt": "b"} {
		p := filepath.Join(other, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		mode := os.FileMode(0o644)
		if name == "run.sh" {
			mode = 0o700
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	if h2, err := Hash(other); err != nil || h2 != h1 {
		t.Fatalf("hash of the copy %s, %v, want %s", h2, err, h1)
	}
	// The mode does not change it (Windows keeps none); one byte, a name
	// or a new file does.
	_ = os.Chmod(filepath.Join(other, "run.sh"), 0o644)
	if h, _ := Hash(other); h != h1 {
		t.Error("the mode changed the hash")
	}
	for i, change := range []func(){
		func() { _ = os.WriteFile(filepath.Join(other, "deep/er/b.txt"), []byte("c"), 0o644) },
		func() { _ = os.Rename(filepath.Join(other, "run.sh"), filepath.Join(other, "run2.sh")) },
		func() { _ = os.WriteFile(filepath.Join(other, "new"), nil, 0o644) },
	} {
		before, _ := Hash(other)
		change()
		if h, _ := Hash(other); h == before {
			t.Errorf("change %d did not change the hash", i)
		}
	}
	if err := os.Symlink("a", filepath.Join(other, "link")); err != nil {
		t.Logf("no symlink here: %v", err)
	} else if _, err := Hash(other); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("hashed a symlink: %v", err)
	}
}

func TestUnpackRefuses(t *testing.T) {
	big := strings.Repeat("x", MaxFile+1)
	for want, es := range map[string][]entry{
		"links and submodules": {{name: "l", typ: tar.TypeSymlink, body: "/etc"}},
		"invalid file name":    {{name: "../x", typ: tar.TypeReg, body: "x"}},
		"invalid file name ":   {{name: "/etc/x", typ: tar.TypeReg, body: "x"}},
		"invalid file name  ":  {{name: "a/./b", typ: tar.TypeReg, body: "x"}},
		"invalid file name   ": {{name: "a\nb", typ: tar.TypeReg, body: "x"}},
		"larger than":          {{name: "big", typ: tar.TypeReg, body: big}},
		"file exists":          {{name: "a", typ: tar.TypeReg, body: "x"}, {name: "a", typ: tar.TypeReg, body: "y"}},
		"not a regular file":   {{name: "fifo", typ: tar.TypeFifo}},
	} {
		err := Unpack(archive(t, es...), t.TempDir())
		if err == nil || !strings.Contains(err.Error(), strings.TrimSpace(want)) {
			t.Errorf("%s: %v", want, err)
		}
	}
	var many []entry
	for i := range MaxFiles + 1 {
		many = append(many, entry{name: "f/" + strconv.Itoa(i), typ: tar.TypeReg})
	}
	if err := Unpack(archive(t, many...), t.TempDir()); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many files: %v", err)
	}
	if err := Unpack(strings.NewReader("not a tar"), t.TempDir()); err == nil {
		t.Error("unpacked garbage")
	}
	if err := Unpack(archive(t), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("unpacked into a missing directory")
	}
}

func FuzzTreeHash(f *testing.F) {
	f.Add([]byte{})
	f.Add(archive(f, entry{name: "a/b.star", typ: tar.TypeReg, mode: 0o755, body: "x"}).Bytes())
	f.Fuzz(func(t *testing.T, b []byte) {
		dir := t.TempDir()
		if err := Unpack(bytes.NewReader(b), dir); err != nil {
			return
		}
		h1, err := Hash(dir)
		if err != nil {
			t.Fatalf("an unpacked tree does not hash: %v", err)
		}
		if h2, _ := Hash(dir); h1 != h2 {
			t.Fatal("hash is not stable")
		}
	})
}
