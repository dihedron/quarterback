package module

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo is a work repository for tests, served as file://.
type repo struct {
	t   testing.TB
	dir string
}

func newRepo(t testing.TB) *repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "tag.gpgSign=false", "-c", "commit.gpgSign=false"}, args...)...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes files (name -> body; a body starting with "#!" is executable)
// and commits them.
func (r *repo) commit(files map[string]string) string {
	r.t.Helper()
	for name, body := range files {
		p := filepath.Join(r.dir, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		mode := os.FileMode(0o644)
		if strings.HasPrefix(body, "#!") {
			mode = 0o755
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			r.t.Fatal(err)
		}
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "c")
	return r.git("rev-parse", "HEAD")
}

func (r *repo) url() string { return "file://" + r.dir }

const testRepo = "example.com/o/lib"

func (r *repo) fetcher() *Fetcher {
	return &Fetcher{URLs: map[string]string{testRepo: r.url()}, AllowFile: true}
}

func TestResolve(t *testing.T) {
	r := newRepo(t)
	c1 := r.commit(map[string]string{"a.star": "x = 1\n"})
	r.git("tag", "v1")
	r.git("tag", "-a", "-m", "annotated", "v2")
	c2 := r.commit(map[string]string{"a.star": "x = 2\n"})
	r.git("tag", "main2")
	f := r.fetcher()
	ctx := context.Background()
	for ref, want := range map[string]string{"v1": c1, "v2": c1, "main": c2, c1: c1} {
		got, branch, err := f.Resolve(ctx, testRepo, ref)
		if err != nil || got != want || branch != (ref == "main") {
			t.Errorf("%s = %s %v %v, want %s", ref, got, branch, err, want)
		}
	}
	r.git("tag", "-f", "v1", c2) // a tag moved upstream
	if got, _, _ := f.Resolve(ctx, testRepo, "v1"); got != c2 {
		t.Errorf("moved tag = %s", got)
	}
	for ref, want := range map[string]string{"nope": "no such tag", "-x": "invalid ref"} {
		if _, _, err := f.Resolve(ctx, testRepo, ref); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", ref, err)
		}
	}
	if _, _, err := (&Fetcher{URLs: f.URLs}).Resolve(ctx, testRepo, "v1"); err == nil || !strings.Contains(err.Error(), "invalid repository URL") {
		t.Errorf("file:// without AllowFile: %v", err)
	}
	// Git's own protocol rule refuses file:// too.
	if err := (&Fetcher{}).run(ctx, "", nil, "ls-remote", r.url()); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("protocol rule: %v", err)
	}
	if _, _, err := (&Fetcher{Git: "/nonexistent/git"}).Resolve(ctx, testRepo, "v1"); err == nil {
		t.Error("ran a missing git")
	}
}

func TestFetch(t *testing.T) {
	r := newRepo(t)
	files := map[string]string{"a.star": "x = 1\n", "lib/b.star": "y = 2\n", "run.sh": "#!/bin/sh\n"}
	c := r.commit(files)
	r.commit(map[string]string{"a.star": "later\n"})
	dest := t.TempDir()
	if err := r.fetcher().Fetch(context.Background(), testRepo, c, dest); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dest, "a.star"))
	if err != nil || string(b) != "x = 1\n" {
		t.Fatalf("a.star = %q, %v", b, err)
	}
	want := t.TempDir()
	for name, body := range files {
		p := filepath.Join(want, name)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		mode := os.FileMode(0o644)
		if strings.HasPrefix(body, "#!") {
			mode = 0o755
		}
		_ = os.WriteFile(p, []byte(body), mode)
	}
	h1, _ := Hash(dest)
	if h2, _ := Hash(want); h1 != h2 || h1 == "" {
		t.Errorf("hash of the fetch %s, of the files %s", h1, h2)
	}
	if err := r.fetcher().Fetch(context.Background(), testRepo, "nope", t.TempDir()); err == nil {
		t.Error("fetched an invalid commit")
	}
	if err := r.fetcher().Fetch(context.Background(), testRepo, strings.Repeat("0", 40), t.TempDir()); err == nil {
		t.Error("fetched a missing commit")
	}
}

func TestFetchRefuses(t *testing.T) {
	r := newRepo(t)
	r.commit(map[string]string{"a.star": "x\n"})
	if err := os.Symlink("/etc/passwd", filepath.Join(r.dir, "link")); err != nil {
		t.Fatal(err)
	}
	link := r.commit(nil)
	r.git("rm", "-q", "link")
	r.commit(nil)
	r.git("update-index", "--add", "--cacheinfo", "160000,"+link+",sub")
	r.git("commit", "-q", "-m", "sub")
	sub := r.git("rev-parse", "HEAD")
	r.git("rm", "-q", "--cached", "sub")
	big := r.commit(map[string]string{"big": strings.Repeat("x", MaxFile+1)})
	for c, want := range map[string]string{link: "symbolic link", sub: "submodule", big: "larger than"} {
		if err := r.fetcher().Fetch(context.Background(), testRepo, c, t.TempDir()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}
}

func TestCheckURL(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://github.com/o/r.git":      true,
		"ssh://git@github.com/o/r.git":    true,
		"git@github.com:o/r.git":          true,
		"https://u:pw@github.com/o/r.git": false,
		"http://github.com/o/r.git":       false,
		"file:///tmp/r":                   false,
		"ext::sh -c id":                   false,
		"--upload-pack=id":                false,
		"https://github.com/o/r?x=1":      false,
	} {
		if err := CheckURL(u); (err == nil) != ok {
			t.Errorf("%s: %v", u, err)
		}
	}
}
