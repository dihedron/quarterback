package output

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/dihedron/sidera/internal/event"
)

var t0 = time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)

// story is a run in which something of every kind happens.
func story() []event.Event {
	at := func(s int, task string, typ event.Type, attrs map[string]any) event.Event {
		return event.Event{TS: t0.Add(time.Duration(s) * time.Second), RunID: "20260701T100000Z-abcdef", TaskID: task, Type: typ, Attrs: attrs}
	}
	op := func(host, name string, more map[string]any) map[string]any {
		m := map[string]any{"host": host, "op": name, "plugin": "std"}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	return []event.Event{
		at(0, "", event.RunStart, map[string]any{"course": "site.star:main", "mode": "apply"}),
		at(0, "main", event.TaskStart, map[string]any{"parent": ""}),
		at(0, "main/p[a]", event.TaskStart, map[string]any{"parent": "main"}),
		at(1, "main/p[a]", event.OpStart, op("a", "file.stat", nil)),
		at(1, "main/p[a]", event.OpEnd, op("a", "file.stat", map[string]any{"ok": true, "changed": false, "duration_ms": 5})),
		at(1, "main/p[a]", event.OpStart, op("a", "file.content", map[string]any{"name": "motd"})),
		at(2, "main/p[a]", event.OpEnd, op("a", "file.content", map[string]any{"name": "motd", "ok": true, "changed": true, "duration_ms": 1200, "diff": "@@ -1 +1 @@\n-old\n+new \x1b]0;evil\a\n"})),
		at(2, "main/p[a]", event.OpStart, op("a", "cmd.run", nil)),
		at(3, "main/p[a]", event.Exec, op("a", "cmd.run", map[string]any{"exit_code": 9, "stderr": strings.Repeat("line\n", 25) + "why\n"})),
		at(3, "main/p[a]", event.Log, map[string]any{"level": "progress", "msg": "half way"}),
		at(3, "main/p[a]", event.Log, map[string]any{"level": "info", "msg": "note", "site": "x:1", "n": 3}),
		at(3, "main/p[a]", event.Log, map[string]any{"level": "error", "msg": "bad"}),
		at(3, "main/p[a]", event.Warn, map[string]any{"msg": "care", "host": "a"}),
		at(3, "main/p[a]", event.OpEnd, op("a", "cmd.run", map[string]any{"ok": false, "error": "exit code 9", "error_kind": "exit_code", "duration_ms": 10})),
		at(3, "main/p[a]", event.TaskEnd, map[string]any{"status": "failed"}),
		at(3, "main", event.OpEnd, op("-", "http.get", map[string]any{"ok": false, "error": "no route", "error_kind": "unreachable"})),
		at(4, "main", event.TaskEnd, map[string]any{"status": "failed"}),
		at(4, "", event.RunEnd, map[string]any{"exit_code": 1, "error": "exit code 9", "main": map[string]any{"n": 1}}),
	}
}

func TestHuman(t *testing.T) {
	var b bytes.Buffer
	s, err := New("human", &b)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range story() {
		if err := s.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	want := `site.star:main  20260701T100000Z-abcdef
~ a  file.content  motd  1.2s
    @@ -1 +1 @@
    -old
    +new \x1b]0;evil\a
- note  n=3
- error: bad
! care  host=a
x a  cmd.run  failed  0.0s
    exit code 9
    stderr:
    ... (6 lines before)
` + strings.Repeat("    line\n", 19) + `    why
x controller  http.get  unreachable
    no route

{
  "n": 1
}

HOST        OK  CHANGED  FAILED  UNREACHABLE  SKIPPED
controller  0   0        0       1            0
a           1   1        1       0            0

run failed in 4.0s
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func live(rows int) (*human, *bytes.Buffer) {
	var b bytes.Buffer
	h := newHuman(&b)
	h.height = func() int { return rows }
	h.now = func() time.Time { return t0.Add(3 * time.Second) }
	return h, &b
}

func TestHumanLive(t *testing.T) {
	h, b := live(20)
	h.color = true
	all := story()
	for _, e := range all[:7] { // the last one leaves a line
		if err := h.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.String(); !strings.Contains(got, "\x1b[33m~\x1b[0m a  file.content") || !strings.HasSuffix(got, "\x1b[?7l\x1b[2mmain\x1b[0m\n  \x1b[2mp[a]\x1b[0m\n\x1b[1m3.0s  ok 1  changed 1  failed 0\x1b[0m\n\x1b[?7h") {
		t.Errorf("%q", got)
	}
	b.Reset()
	_ = h.Write(all[7])
	if b.Len() > 0 || !h.dirty {
		t.Errorf("drew at once: %q", b)
	}
	_ = h.print("")
	if got := b.String(); !strings.HasPrefix(got, "\x1b[3A\r\x1b[J") || !strings.Contains(got, "a  cmd.run \x1b[2m1.0s") {
		t.Errorf("%q", got)
	}
	b.Reset()
	if err := h.Close(); err != nil || b.String() != "\x1b[4A\r\x1b[J" {
		t.Errorf("%q, %v", b, err)
	}
}

func TestHumanLiveIsBounded(t *testing.T) {
	h, _ := live(10)
	for range 30 {
		h.tasks = append(h.tasks, &task{id: "gone/t", parent: "gone"})
	}
	if l := h.live(9); len(l) != 9 || l[7] != "... and 23 more" {
		t.Errorf("%d lines: %q", len(l), l)
	}
}

// The redrawing goroutine and the events do not meet.
func TestHumanRedraw(t *testing.T) {
	h, b := live(20)
	h.stop, h.done = make(chan struct{}), make(chan struct{})
	go h.redraw()
	_ = h.Write(story()[1])
	time.Sleep(250 * time.Millisecond)
	_ = h.Write(story()[2])
	if err := h.Close(); err != nil || !strings.Contains(b.String(), "main\n") {
		t.Errorf("%q, %v", b, err)
	}
	if err := h.Close(); err != nil {
		t.Error(err)
	}
}

func TestHumanErrors(t *testing.T) {
	h := newHuman(broken{})
	if err := h.Write(story()[0]); err == nil {
		t.Error("a broken terminal was not reported")
	}
	var b bytes.Buffer
	h = newHuman(&b)
	_ = h.Write(event.Event{TS: t0, Type: event.RunEnd, Attrs: map[string]any{"exit_code": 3, "error": "no such course"}})
	if b.String() != "\nno such course\n\nrun error in 0.0s\n" {
		t.Errorf("%q", b.String())
	}
}

func TestDefaultKind(t *testing.T) {
	s, err := New("", &bytes.Buffer{})
	if _, ok := s.(*plain); !ok || err != nil {
		t.Errorf("%T, %v", s, err)
	}
}

func TestHumanCheck(t *testing.T) {
	at := func(typ event.Type, attrs map[string]any) event.Event {
		return event.Event{TS: t0, RunID: "20260701T100000Z-abcdef", TaskID: "main", Type: typ, Attrs: attrs}
	}
	end := func(name string, more map[string]any) event.Event {
		m := map[string]any{"host": "-", "op": name, "plugin": "p", "ok": true}
		for k, v := range more {
			m[k] = v
		}
		return at(event.OpEnd, m)
	}
	var b bytes.Buffer
	s, err := New("human", &b)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []event.Event{
		at(event.RunStart, map[string]any{"course": "site.star:main", "mode": "check"}),
		end("os.server", map[string]any{"changed": true, "diff": "+server\n"}),
		end("cmd.run", map[string]any{"changed": true, "reason": "would_run"}),
		end("dns.record", map[string]any{"skipped": true, "reason": "inputs_unknown", "unknown": []any{"ip"}, "origins": []any{"os.server().out.ipv4"}}),
		end("pkg.install", map[string]any{"skipped": true, "reason": "preflight"}),
		at(event.RunEnd, map[string]any{"exit_code": 0}),
	} {
		if err := s.Write(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	want := `site.star:main  check  20260701T100000Z-abcdef
~ controller  os.server  would change
    +server
~ controller  cmd.run  would run
? controller  dns.record  would run, inputs unknown: ip (os.server().out.ipv4)
? controller  pkg.install  not checked: an earlier step may provide what it needs

HOST        OK  WOULD CHANGE  FAILED  UNREACHABLE  UNKNOWN
controller  0   2             0       0            2

simulation ok in 0.0s
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// A course's style paints its message, only when colour is on.
func TestHumanStyles(t *testing.T) {
	ev := func(typ event.Type, attrs map[string]any) event.Event {
		return event.Event{TS: t0, RunID: "r", TaskID: "main", Type: typ, Attrs: attrs}
	}
	for _, color := range []bool{true, false} {
		var b strings.Builder
		h := newHuman(&b)
		h.color = color
		for _, e := range []event.Event{
			ev(event.Log, map[string]any{"level": "info", "msg": "all good", "style": "ok"}),
			ev(event.Warn, map[string]any{"msg": "a\nb", "style": "error"}),
			ev(event.Log, map[string]any{"level": "info", "msg": "\x1b]0;evil\a", "style": "em"}),
			ev(event.Log, map[string]any{"level": "info", "msg": "plain", "style": "no-such"}),
		} {
			if err := h.Write(e); err != nil {
				t.Fatal(err)
			}
		}
		want := "- all good\n! a\n  b\n- \\x1b]0;evil\\a\n- plain\n"
		if color {
			want = "\x1b[2m-\x1b[0m \x1b[32mall good\x1b[0m\n\x1b[33m!\x1b[0m \x1b[31ma\n  b\x1b[0m\n\x1b[2m-\x1b[0m \x1b[1m\\x1b]0;evil\\a\x1b[0m\n\x1b[2m-\x1b[0m plain\n"
		}
		if got := b.String(); got != want {
			t.Errorf("color %v: %q, want %q", color, got, want)
		}
	}
}
