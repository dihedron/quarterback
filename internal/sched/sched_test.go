package sched

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dihedron/quarterback/internal/durability"
	"github.com/dihedron/quarterback/internal/inventory"
)

func hosts(t testing.TB, n int) inventory.HostSet {
	t.Helper()
	b := inventory.NewBuilder()
	for i := range n {
		if err := b.AddHost(inventory.Spec{Name: fmt.Sprintf("h%02d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	inv, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	return inv.All()
}

func newSched(t testing.TB, o Options) *Scheduler {
	t.Helper()
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// run runs main on a fresh scheduler.
func run(t testing.TB, o Options, main Func) (any, error) {
	t.Helper()
	return newSched(t, o).Run(context.Background(), durability.RunSpec{RunID: "r"}, main)
}

func names(s inventory.HostSet) []string {
	var out []string
	for _, h := range s.Hosts() {
		out = append(out, h.Name)
	}
	return out
}

func states(f Fanout) string {
	var b strings.Builder
	for _, o := range f.Outcomes() {
		b.WriteString(o.State.String()[:1])
	}
	return b.String()
}

var errBoom = errors.New("boom")

func TestNewOptions(t *testing.T) {
	for _, o := range []Options{{Forks: -1}, {OpTimeout: -1}, {RunTimeout: -1}} {
		if _, err := New(o); err == nil {
			t.Fatalf("New(%+v) accepted", o)
		}
	}
	s := newSched(t, Options{})
	if cap(s.forks) != DefaultForks || s.dur.Name() != "none" {
		t.Fatalf("defaults: forks %d, durability %s", cap(s.forks), s.dur.Name())
	}
}

func TestRunOnce(t *testing.T) {
	s := newSched(t, Options{})
	v, err := s.Run(context.Background(), durability.RunSpec{}, func(_ context.Context, t *Task) (any, error) {
		return t.ID() + "|" + t.Parent(), nil
	})
	if v != "main|" || err != nil {
		t.Fatalf("Run = %v, %v", v, err)
	}
	if _, err := s.Run(context.Background(), durability.RunSpec{}, nil); err == nil {
		t.Fatal("second Run accepted")
	}
}

func TestTaskIDs(t *testing.T) {
	hs := hosts(t, 2)
	var mu sync.Mutex
	var ids []string
	record := func(id string) { mu.Lock(); ids = append(ids, id); mu.Unlock() }
	body := func(_ context.Context, t *Task, _ *inventory.Host) (any, error) { record(t.ID()); return nil, nil }
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		for range 2 {
			if _, err := t.Parallel(ctx, "a.star:9", hs, body, Policy{}); err != nil {
				return nil, err
			}
		}
		if _, err := t.Serial(ctx, "a.star:12", hs, body, SerialPolicy{}); err != nil {
			return nil, err
		}
		var fs []*Future
		for range 2 {
			f, err := t.Spawn(ctx, "a.star:3", func(ctx context.Context, t *Task) (any, error) {
				record(t.ID())
				_, err := t.Parallel(ctx, "b.star:1", hs, body, Policy{})
				return nil, err
			})
			if err != nil {
				return nil, err
			}
			fs = append(fs, f)
		}
		_, err := t.Join(fs, Threshold{})
		return nil, err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(ids)
	want := []string{
		"main/parallel@a.star:9#2/h00", "main/parallel@a.star:9#2/h01",
		"main/parallel@a.star:9/h00", "main/parallel@a.star:9/h01",
		"main/serial@a.star:12/h00", "main/serial@a.star:12/h01",
		"main/spawn@a.star:3#1", "main/spawn@a.star:3#1/parallel@b.star:1/h00", "main/spawn@a.star:3#1/parallel@b.star:1/h01",
		"main/spawn@a.star:3#2", "main/spawn@a.star:3#2/parallel@b.star:1/h00", "main/spawn@a.star:3#2/parallel@b.star:1/h01",
	}
	if !slices.Equal(ids, want) {
		t.Fatalf("ids:\n%s\nwant:\n%s", strings.Join(ids, "\n"), strings.Join(want, "\n"))
	}
}

func TestInvalidSite(t *testing.T) {
	one := hosts(t, 1)
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		for _, site := range []string{"", "a#1", "a\nb"} {
			if _, err := t.Parallel(ctx, site, one, nil, Policy{}); err == nil {
				return nil, fmt.Errorf("parallel at %q accepted", site)
			}
			if _, err := t.Serial(ctx, site, one, nil, SerialPolicy{}); err == nil {
				return nil, fmt.Errorf("serial at %q accepted", site)
			}
			if _, err := t.Spawn(ctx, site, nil); err == nil {
				return nil, fmt.Errorf("spawn at %q accepted", site)
			}
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestParallelOrderAndHelpers(t *testing.T) {
	hs := hosts(t, 20)
	var f Fanout
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		var err error
		f, err = t.Parallel(ctx, "p:1", hs, func(_ context.Context, _ *Task, h *inventory.Host) (any, error) {
			n := int(h.Name[2] - '0')
			time.Sleep(time.Duration(20-n) * time.Millisecond / 4) // later hosts finish first
			if h.Name == "h03" || h.Name == "h07" {
				return nil, errBoom
			}
			return h.Name, nil
		}, Policy{MaxFail: Threshold{Count: 2}})
		return nil, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.Len() != 20 || f.Count(StateFailed) != 2 || f.Count(StateOK) != 18 {
		t.Fatalf("states %s", states(f))
	}
	vals := f.Values()
	if len(vals) != 18 || vals[0] != "h00" || vals[3] != "h04" || vals[17] != "h19" {
		t.Fatalf("values not in inventory order: %v", vals)
	}
	if got := names(f.Failed()); !slices.Equal(got, []string{"h03", "h07"}) {
		t.Fatalf("Failed = %v", got)
	}
	if f.OK().Len() != 18 {
		t.Fatalf("OK = %v", names(f.OK()))
	}
	h3 := hs.Hosts()[3]
	if o, ok := f.Get(h3); !ok || o.OK() || !errors.Is(o.Err, errBoom) || o.Task != "main/parallel@p:1/h03" {
		t.Fatalf("Get(h03) = %+v, %v", o, ok)
	}
	if _, ok := f.Get(nil); ok {
		t.Fatal("Get(nil) found")
	}
}

func TestParallelMaxFail(t *testing.T) {
	hs := hosts(t, 10)
	fail3 := func(_ context.Context, _ *Task, h *inventory.Host) (any, error) {
		if h.Name < "h03" {
			return nil, fmt.Errorf("%s: %w", h.Name, errBoom)
		}
		return nil, nil
	}
	for _, tc := range []struct {
		max  Threshold
		fail bool
	}{
		{Threshold{}, true},
		{Threshold{Count: 2}, true},
		{Threshold{Count: 3}, false},
		{Threshold{Percent: 29}, true}, // 2 allowed
		{Threshold{Percent: 30}, false},
	} {
		var f Fanout
		_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
			var err error
			f, err = t.Parallel(ctx, "p:1", hs, fail3, Policy{MaxFail: tc.max})
			return nil, err
		})
		if f.Count(StateFailed) != 3 || f.Count(StateOK) != 7 {
			t.Fatalf("%+v: states %s", tc.max, states(f))
		}
		var fe *FailError
		if tc.fail != errors.As(err, &fe) {
			t.Fatalf("%+v: err = %v", tc.max, err)
		}
		if tc.fail {
			if fe.Failed != 3 || fe.Total != 10 || len(fe.Errs) != 3 || !errors.Is(err, errBoom) {
				t.Fatalf("%+v: %+v", tc.max, fe)
			}
			if msg := err.Error(); !strings.Contains(msg, "main/parallel@p:1: 3 of 10 failed") || !strings.Contains(msg, "h00: boom (and 2 more)") {
				t.Fatalf("message %q", msg)
			}
		}
	}
}

func TestThreshold(t *testing.T) {
	for _, m := range []Threshold{{Count: -1}, {Percent: -1}, {Percent: 101}, {Count: 1, Percent: 1}} {
		if _, err := m.Allowed(10); err == nil {
			t.Fatalf("%+v accepted", m)
		}
	}
	if n, _ := (Threshold{Percent: 50}).Allowed(3); n != 1 {
		t.Fatalf("50%% of 3 = %d, want 1 (rounded down)", n)
	}
	one := hosts(t, 1)
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		if _, err := t.Parallel(ctx, "p:1", one, nil, Policy{MaxFail: Threshold{Count: -1}}); err == nil {
			return nil, errors.New("parallel: bad max_fail accepted")
		}
		if _, err := t.Parallel(ctx, "p:2", one, nil, Policy{Limit: -1}); err == nil {
			return nil, errors.New("parallel: bad limit accepted")
		}
		if _, err := t.Serial(ctx, "s:1", one, nil, SerialPolicy{MaxFail: Threshold{Percent: 200}}); err == nil {
			return nil, errors.New("serial: bad max_fail accepted")
		}
		if _, err := t.Serial(ctx, "s:2", one, nil, SerialPolicy{Batch: []inventory.Size{{}}}); err == nil {
			return nil, errors.New("serial: bad batch accepted")
		}
		if _, err := t.Serial(ctx, "s:3", one, nil, SerialPolicy{Pause: -time.Second}); err == nil {
			return nil, errors.New("serial: bad pause accepted")
		}
		if _, err := t.Join(nil, Threshold{Count: -1}); err == nil {
			return nil, errors.New("join: bad max_fail accepted")
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestParallelLimit(t *testing.T) {
	hs := hosts(t, 30)
	var active, peak atomic.Int32
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		_, err := t.Parallel(ctx, "p:1", hs, func(context.Context, *Task, *inventory.Host) (any, error) {
			n := active.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(time.Millisecond)
			active.Add(-1)
			return nil, nil
		}, Policy{Limit: 4})
		return nil, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if p := peak.Load(); p > 4 || p < 2 {
		t.Fatalf("peak %d, limit 4", p)
	}
}

func TestFailFastStopsExactly(t *testing.T) {
	hs := hosts(t, 10)
	var started []string
	var f Fanout
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		var err error
		f, err = t.Parallel(ctx, "p:1", hs, func(_ context.Context, _ *Task, h *inventory.Host) (any, error) {
			started = append(started, h.Name) // limit 1: one at a time
			if h.Name == "h03" || h.Name == "h04" {
				return nil, errBoom
			}
			return nil, nil
		}, Policy{Limit: 1, MaxFail: Threshold{Count: 1}, FailFast: true})
		return nil, err
	})
	var fe *FailError
	if !errors.As(err, &fe) || fe.Failed != 2 || fe.Allowed != 1 {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(started, ","); got != "h00,h01,h02,h03,h04" {
		t.Fatalf("started %s", got)
	}
	if s := states(f); s != "oooffsssss" {
		t.Fatalf("states %s", s)
	}
}

func TestFailFastCooperative(t *testing.T) {
	hs := hosts(t, 2)
	inFlight := make(chan struct{})
	var secondRan, firstFinished atomic.Bool
	var f Fanout
	_, err := run(t, Options{}, func(ctx context.Context, t *Task) (any, error) {
		var err error
		f, err = t.Parallel(ctx, "p:1", hs, func(ctx context.Context, t *Task, h *inventory.Host) (any, error) {
			if h.Name == "h00" {
				<-inFlight
				return nil, errBoom
			}
			_, err := t.Op(ctx, Call{Host: h, Op: "x.slow"}, func(c context.Context) (any, error) {
				close(inFlight)
				<-ctx.Done() // the body is cancelled while this op is in flight...
				if c.Err() != nil {
					return nil, c.Err() // ...but the op is not
				}
				firstFinished.Store(true)
				return nil, nil
			})
			if err != nil {
				return nil, err
			}
			_, err = t.Op(ctx, Call{Host: h, Op: "x.next"}, func(context.Context) (any, error) {
				secondRan.Store(true)
				return nil, nil
			})
			return nil, err
		}, Policy{FailFast: true})
		return nil, err
	})
	if err == nil {
		t.Fatal("no error")
	}
	if !firstFinished.Load() || secondRan.Load() {
		t.Fatalf("in-flight op finished: %v, next op ran: %v", firstFinished.Load(), secondRan.Load())
	}
	if s := states(f); s != "fc" {
		t.Fatalf("states %s", s)
	}
	o, _ := f.Get(hs.Hosts()[1])
	if !errors.Is(o.Err, ErrStopped) || !strings.Contains(o.Err.Error(), "host h01: x.next: not started") {
		t.Fatalf("cancelled body err = %v", o.Err)
	}
}
