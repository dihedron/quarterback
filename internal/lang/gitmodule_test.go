package lang

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pluginv1 "github.com/dihedron/sidera/pkg/plugin/v1"
)

const gitDir = ".sidera/modules/github.com/o/lib@0123456789abcdef0123456789abcdef01234567"

// gitProject has a module from Git (in the cache, as Store.Dir gives it)
// next to project files of the same names.
func gitProject(t *testing.T, test string) (*Loader, *Registry, string) {
	t.Helper()
	reg, err := NewRegistry(noCall{fake{&pluginv1.Manifest{Name: "p", Operations: []*pluginv1.Operation{
		{Namespace: "t", Name: "cp", Kind: pluginv1.OperationKind_OPERATION_KIND_TARGET, Input: &pluginv1.Schema{Fields: []*pluginv1.Field{
			{Name: "src", Type: typ(pluginv1.Kind_KIND_STRING), ProjectFile: true},
			{Name: "dest", Type: typ(pluginv1.Kind_KIND_STRING)},
		}}},
	}}}, t})
	if err != nil {
		t.Fatal(err)
	}
	dir := project(t, map[string]string{
		gitDir + "/app/main.star": testFile("gitmodule/app.star"),
		gitDir + "/lib/b.star":    "who = \"module\"\n",
		gitDir + "/app/files/a":   "a\n",
		"lib/b.star":              "who = \"project\"\n",
		"main_test.star":          test,
	})
	l, err := NewLoader(LoaderOptions{Root: dir, Ops: reg.Ops, Git: func(repo, ref string) (string, error) {
		if repo != "github.com/o/lib" || ref != "v1" {
			return "", errors.New("not in sidera.lock")
		}
		return gitDir, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, reg, dir
}

func TestGitModules(t *testing.T) {
	for entry, want := range map[string]string{
		"test_files":  "",
		"test_escape": "a module's files are paths in its own tree",
	} {
		l, reg, dir := gitProject(t, strings.Replace(testFile("gitmodule/module_test.star"), "GITDIR", gitDir, 1))
		p, err := Load(l, filepath.Join(dir, "main_test.star"), entry)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Run(context.Background(), RunOptions{RunID: "test", Mode: TestMode, Now: TestNow, Registry: reg})
		if (want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", entry, err, want)
		}
	}
	// The project's own calls are not rewritten.
	l, reg, dir := gitProject(t, testFile("gitmodule/project_test.star"))
	p, err := Load(l, filepath.Join(dir, "main_test.star"), "test_x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background(), RunOptions{RunID: "test", Mode: TestMode, Now: TestNow, Registry: reg}); err != nil {
		t.Error(err)
	}
	if _, ok := l.FileDir("@git//github.com/o/lib:app/main.star@v1"); ok {
		t.Error("FileDir of a module not loaded")
	}
	if _, err := l.Load("@git//github.com/o/lib:app/main.star@v1"); err != nil {
		t.Fatal(err)
	}
	if d, ok := l.FileDir("@git//github.com/o/lib:app/main.star@v1"); !ok || d != gitDir {
		t.Errorf("FileDir = %s, %v", d, ok)
	}
	for _, f := range []string{"main_test.star", "@git//github.com/o/other:a.star@v1", "@git//bad"} {
		if _, ok := l.FileDir(f); ok {
			t.Errorf("FileDir(%s) ok", f)
		}
	}
	if _, err := l.Load("@git//github.com/o/other:a.star@v1"); err == nil || !strings.Contains(err.Error(), "not in sidera.lock") {
		t.Errorf("unpinned: %v", err)
	}
	if _, err := l.Load("@git//github.com/o/lib:nope.star@v1"); err == nil {
		t.Error("loaded a missing file of the module")
	}
}

func TestLintGitModules(t *testing.T) {
	l, reg, dir := gitProject(t, testFile("gitmodule/lint_test.star"))
	if err := writeFile(filepath.Join(dir, gitDir, "app/more.star"), testFile("gitmodule/more.star")); err != nil {
		t.Fatal(err)
	}
	_, err := Lint(l, filepath.Join(dir, "main_test.star"), "main", reg)
	if err == nil {
		t.Fatal("no findings")
	}
	msg := err.Error()
	for _, want := range []string{
		`@git//github.com/o/lib:app/more.star@v1:5:19: src "app/files/missing": no such file in the module`,
		`@git//github.com/o/lib:app/more.star@v1:6:19: src "../main_test.star": a module's files are paths in its own tree`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("findings %s\nmiss %s", msg, want)
		}
	}
	if strings.Count(msg, "\n")+1 != 3 || !strings.Contains(msg, `main.star@v1:10:19: src "../../x"`) {
		t.Errorf("findings %s", msg)
	}
}

func writeFile(p, s string) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(s), 0o600)
}
