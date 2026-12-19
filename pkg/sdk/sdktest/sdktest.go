// Package sdktest is the conformance harness of the plugin SDK (spec §6): it
// runs an operation twice with the real engine, against a test container,
// and fails if the second run reports a change.
package sdktest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.starlark.net/starlark"

	"github.com/dihedron/quarterback/internal/inventory"
	"github.com/dihedron/quarterback/internal/lang"
	"github.com/dihedron/quarterback/internal/plugin"
	"github.com/dihedron/quarterback/internal/secret"
	pluginv1 "github.com/dihedron/quarterback/pkg/plugin/v1"
	"github.com/dihedron/quarterback/pkg/sdk"
)

// Target is what operations on hosts act on; Shell is one.
type Target = plugin.Transport

// Idempotent runs call twice and checks the contract of an idempotent
// operation: the first run changes something, the second nothing. call is
// the operation call as a play writes it, with h as the host:
//
//	sdktest.Idempotent(t, p, sdktest.Shell{Argv: []string{"docker", "exec", "-i", "debian"}},
//		`file.content(h, path = "/etc/motd", data = "hello")`)
func Idempotent(t testing.TB, p *sdk.Plugin, target Target, call string) {
	t.Helper()
	if err := idempotent(t.Context(), t.TempDir(), p, target, call); err != nil {
		t.Fatalf("%s: %v", call, err)
	}
}

func idempotent(ctx context.Context, dir string, p *sdk.Plugin, target Target, call string) error {
	for i, want := range []bool{true, false} {
		changed, err := once(ctx, dir, p, target, call)
		switch {
		case err != nil:
			return fmt.Errorf("run %d: %w", i+1, err)
		case want && !changed:
			return errors.New("the first run changed nothing: start from a state that needs the change")
		case !want && changed:
			return errors.New("not idempotent: the second run reports a change")
		}
	}
	return nil
}

// once runs call in a play of its own and says whether it reports a change.
func once(ctx context.Context, dir string, p *sdk.Plugin, target Target, call string) (bool, error) {
	set, err := plugin.Embed(ctx, p, plugin.Options{Transport: target})
	if err != nil {
		return false, err
	}
	defer set.Close()
	var src strings.Builder
	for _, ns := range p.Namespaces {
		fmt.Fprintf(&src, "load(%q, %q)\n", "@op//"+ns.Name, ns.Name)
	}
	fmt.Fprintf(&src, "def main(ctx):\n    h = ctx.inventory.host(\"target\")\n    return (%s).changed\n", call)
	file := filepath.Join(dir, "site.star")
	if err := os.WriteFile(file, []byte(src.String()), 0o600); err != nil {
		return false, err
	}
	b := inventory.NewBuilder()
	if err := b.AddHost(inventory.Spec{Name: "target"}); err != nil {
		return false, err
	}
	inv, err := b.Build()
	if err != nil {
		return false, err
	}
	l, err := lang.NewLoader(lang.LoaderOptions{Root: dir, Ops: set.Ops})
	if err != nil {
		return false, err
	}
	defer func() { _ = l.Close() }()
	prog, err := lang.Load(l, file, "")
	if err != nil {
		return false, err
	}
	v, err := prog.Run(ctx, lang.RunOptions{Now: time.Now(), Inventory: inv, Resolve: secret.Resolver{Root: dir}.Resolve})
	return v == starlark.True, err
}

// Shell is a target reached by a command that runs its arguments there, such
// as {"docker", "exec", "-i", NAME} or {"lxc", "exec", NAME, "--"}; without
// one, the target is this machine. _become is ignored: choose the user in
// Argv.
type Shell struct{ Argv []string }

var _ Target = Shell{}

func (s Shell) run(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer, env map[string]string, script string, args ...string) error {
	argv := append([]string{}, s.Argv...)
	if len(env) > 0 {
		argv = append(argv, "env")
		for k, v := range env {
			argv = append(argv, k+"="+v)
		}
	}
	argv = append(append(argv, "sh", "-c", script, "sh"), args...)
	c := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // a test runs the command it was given
	c.Stdin, c.Stdout, c.Stderr = stdin, stdout, stderr
	return c.Run()
}

// must runs a script of the harness itself.
func (s Shell) must(ctx context.Context, stdin io.Reader, stdout io.Writer, script string, args ...string) error {
	var stderr bytes.Buffer
	if err := s.run(ctx, stdin, stdout, &stderr, nil, script, args...); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Exec runs a scriptlet. Interpreters other than sh are refused.
func (s Shell) Exec(ctx context.Context, _ *inventory.Host, _ string, r *pluginv1.ExecRequest) (*pluginv1.ExecResponse, error) {
	if i := r.GetInterpreter(); i != "" && i != "sh" {
		return nil, fmt.Errorf("sdktest: interpreter %q is not supported", i)
	}
	var stdout, stderr bytes.Buffer
	err := s.run(ctx, bytes.NewReader(r.GetStdin()), &stdout, &stderr, r.GetEnv(), r.GetScript(), r.GetArgs()...)
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() < 0) {
		return nil, err
	}
	code := 0
	if exit != nil {
		code = exit.ExitCode()
	}
	return &pluginv1.ExecResponse{ExitCode: int32(code), Stdout: stdout.Bytes(), Stderr: stderr.Bytes()}, nil //nolint:gosec // an exit code
}

// Put writes a file atomically.
func (s Shell) Put(ctx context.Context, _ *inventory.Host, _ string, f *pluginv1.PutHeader, data io.Reader) error {
	b, err := io.ReadAll(data) // a transfer cut short must not be renamed into place
	if err != nil {
		return err
	}
	return s.must(ctx, bytes.NewReader(b), nil,
		`set -eu; t="$1.qb$$"; trap 'rm -f "$t"' EXIT; cat >"$t"; chmod "$2" "$t"; [ -z "$3" ] || chown "$3" "$t"; mv "$t" "$1"`,
		f.GetPath(), strconv.FormatUint(uint64(f.GetMode()), 8), f.GetOwner())
}

// Get reads a file.
func (s Shell) Get(ctx context.Context, _ *inventory.Host, _, path string, w io.Writer) error {
	return s.must(ctx, nil, w, `cat -- "$1"`, path)
}

// Features looks the names up in the PATH.
func (s Shell) Features(ctx context.Context, _ *inventory.Host, names []string) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range names {
		var b bytes.Buffer
		if err := s.must(ctx, nil, &b, `command -v -- "$1" || :`, n); err != nil {
			return nil, err
		}
		if p := strings.TrimSpace(b.String()); p != "" {
			out[n] = p
		}
	}
	return out, nil
}
