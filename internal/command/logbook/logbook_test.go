package logbook

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/dihedron/sidereal/internal/event"
	"github.com/dihedron/sidereal/internal/exitcode"
	rec "github.com/dihedron/sidereal/internal/logbook"
	"github.com/dihedron/sidereal/internal/output"
	"github.com/dihedron/sidereal/internal/redact"
	"github.com/jessevdk/go-flags"
)

const (
	runA = "20261219T080000Z-aaaaaa"
	runB = "20261219T090000Z-bbbbbb"
)

// run parses args as the program does and gives what the command printed.
func run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	was := Stdout
	Stdout = &out
	t.Cleanup(func() { Stdout = was })
	var cmds struct {
		Logbook Logbook `command:"logbook"`
	}
	_, err := flags.NewParser(&cmds, flags.HelpFlag|flags.PassDoubleDash).ParseArgs(args)
	return out.String(), err
}

// makeRun writes a record and returns what the plain renderer printed live.
func makeRun(t *testing.T, root, id string, web02 map[string]any) string {
	t.Helper()
	w, err := rec.Create(root, id)
	if err != nil {
		t.Fatal(err)
	}
	var live bytes.Buffer
	plain, _ := output.New("plain", &live)
	r := redact.New()
	r.Add("hunter22-secret")
	clock := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC)
	b := event.NewBus(id, r, func() time.Time { clock = clock.Add(time.Second); return clock }, plain, w)
	_ = b.Emit("", event.RunStart, map[string]any{"course": "site.star:main", "mode": "apply"})
	_ = b.Emit("main/web-01", event.OpEnd, map[string]any{"host": "web-01", "op": "pkg.package", "ok": true, "changed": true, "stderr": "using hunter22-secret"})
	_ = b.Emit("main/web-02", event.OpEnd, web02)
	_ = b.Emit("", event.RunEnd, map[string]any{"exit_code": 0})
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	return live.String()
}

// show re-renders a record exactly as the run printed it, secrets masked
func TestShow(t *testing.T) {
	root := t.TempDir()
	live := makeRun(t, root, runA, map[string]any{"host": "web-02", "op": "pkg.package", "ok": true})
	got, err := run(t, "logbook", "show", "--dir", root, runA)
	if err != nil {
		t.Fatal(err)
	}
	if got != live {
		t.Errorf("show:\n%s\nlive:\n%s", got, live)
	}
	if strings.Contains(got, "hunter22") {
		t.Error("a secret leaks")
	}
	js, err := run(t, "logbook", "show", "--dir", root, "-o", "json", runA)
	if err != nil || strings.Count(js, "\n") != 4 || !strings.Contains(js, `"seq":4`) {
		t.Errorf("%v\n%s", err, js)
	}
	if _, err := run(t, "logbook", "show", "--dir", root, "../../etc"); err == nil {
		t.Error("a path was accepted as a run ID")
	}
	if _, err := run(t, "logbook", "show", "--dir", root, runB); err == nil {
		t.Error("a missing run was shown")
	}
	if _, err := run(t, "logbook", "show", "--dir", root, "-o", "xml", runA); err == nil {
		t.Error("an unknown output was accepted")
	}
}

func TestList(t *testing.T) {
	root := t.TempDir()
	got, err := run(t, "logbook", "list", "--dir", root)
	if err != nil || !strings.HasPrefix(got, "no run records") {
		t.Fatalf("%v %q", err, got)
	}
	makeRun(t, root, runA, map[string]any{"host": "web-02", "op": "pkg.package", "ok": true})
	got, err = run(t, "logbook", "list", "--dir", root)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "RUN ID") {
		t.Fatalf("%q", got)
	}
	for _, want := range []string{runA, "2026-12-19T08:00:01Z", "3s", "ok", "site.star:main"} {
		if !strings.Contains(lines[1], want) {
			t.Errorf("no %q in %q", want, lines[1])
		}
	}
}

func TestDiff(t *testing.T) {
	root := t.TempDir()
	makeRun(t, root, runA, map[string]any{"host": "web-02", "op": "pkg.package", "ok": true})
	makeRun(t, root, runB, map[string]any{"host": "web-02", "op": "pkg.package", "ok": false, "error_kind": "timeout"})
	got, err := run(t, "logbook", "diff", "--dir", root, runA, runB)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"web-02 pkg.package #1 (main/web-02): ok -> failed", "web-02: ok=1 changed=0 failed=0 unreachable=0 skipped=0 -> ok=0 changed=0 failed=1"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if _, err := run(t, "logbook", "diff", "--dir", root, "--exit-code", runA, runB); exitcode.Of(err) != exitcode.Failed || exitcode.Message(err) != "" {
		t.Errorf("--exit-code: %v", err)
	}
	same, err := run(t, "logbook", "diff", "--dir", root, "--exit-code", runA, runA)
	if err != nil || same != "no differences\n" {
		t.Errorf("%v %q", err, same)
	}
	if _, err := run(t, "logbook", "diff", "--dir", root, runA, "bad"); err == nil {
		t.Error("an invalid run ID was accepted")
	}
	if _, err := run(t, "logbook", "diff", "--dir", root, "bad", runA); err == nil {
		t.Error("an invalid run ID was accepted")
	}
}
