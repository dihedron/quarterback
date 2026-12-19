package std_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/quarterback/internal/inventory"
	"github.com/dihedron/quarterback/internal/lang"
	"github.com/dihedron/quarterback/internal/plugin"
	"github.com/dihedron/quarterback/internal/std"
	"github.com/dihedron/quarterback/pkg/sdk/sdktest"
)

func TestCmdRun(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil || os.Getuid() < 0 {
		t.Skip("no POSIX sh here")
	}
	set, err := plugin.Embed(t.Context(), std.Plugin("1.0.0"), plugin.Options{Transport: sdktest.Shell{}})
	if err != nil {
		t.Fatal(err)
	}
	defer set.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "site.star")
	if err := os.WriteFile(file, []byte(`
load("@op//cmd", "cmd")
def main(ctx):
    h = host("a")
    def out(**kw):
        r = cmd.run(h, **kw).out
        return (r.exit_code, r.stdout, r.stderr)
    def err(**kw):
        e = attempt(cmd.run, h, **kw).error
        return (e.kind, e.message)
    return [
        cmd.run(h, argv = ["true"]).changed,
        out(argv = ["echo", "a  b", "$HOME", "-n"]),
        out(argv = ["cat"], stdin = b"in"),
        out(argv = ["pwd"], dir = "/"),
        out(argv = ["false"], ok_codes = [0, 1]),
        err(argv = ["sh", "-c", "echo oops >&2; exit 9"]),
        err(argv = ["sh", "-c", "printf '%0600d' 0 >&2; exit 9"]) == ("exit_code", "sh: exit code 9: ..." + "0" * 500),
        err(argv = ["false"], ok_codes = [2]),
        err(argv = []),
        err(argv = ["true"], dir = "/no/such/dir")[0],
    ]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := lang.NewLoader(lang.LoaderOptions{Root: dir, Ops: set.Ops})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	p, err := lang.Load(l, file, "")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventory.NewBuilder().Build()
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Run(t.Context(), lang.RunOptions{Inventory: inv})
	if err != nil {
		t.Fatal(err)
	}
	want := `[True, (0, "a  b $HOME -n\n", ""), (0, "in", ""), (0, "/\n", ""), (1, "", ""), ("exit_code", "sh: exit code 9: oops"), True, ("exit_code", "false: exit code 1"), ("invalid_argument", "argv: no command"), "exit_code"]`
	if got := strings.TrimSpace(v.String()); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}
