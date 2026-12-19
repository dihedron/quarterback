package lang

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"go.starlark.net/starlark"
	"go.starlark.net/syntax"

	"github.com/dihedron/quarterback/internal/event"
	"github.com/dihedron/quarterback/internal/sched"
	pluginv1 "github.com/dihedron/quarterback/pkg/plugin/v1"
)

// resultType is the type name of an operation's Result (spec §4).
const resultType = "result"

// closeTimeout bounds how long closing an endpoint may hold the run's end.
const closeTimeout = 10 * time.Second

// The error kinds the engine gives; a plugin adds its own.
const (
	KindPlugin   = "plugin"          // the plugin failed, not the operation
	KindContract = "plugin_contract" // its answer breaks its own schema
	KindEndpoint = "endpoint_unreachable"
	KindSecret   = "secret"
)

// OpError is a failed operation.
type OpError struct {
	Kind, Host, Op, Message string
}

func (e *OpError) Error() string { return e.Message }

// options are the engine's own arguments of a call (spec §6).
type options struct {
	timeout time.Duration
	become  string
	name    string
}

var userName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}\$?$`)

// split takes the options out of the arguments of a call.
func (o *Operation) split(kwargs []starlark.Tuple) (options, map[string]starlark.Value, error) {
	opt := options{timeout: o.timeout}
	if o.Desc.GetRequiresBecome() {
		opt.become = "root"
	}
	given := map[string]starlark.Value{}
	for _, kv := range kwargs {
		k, v := string(kv[0].(starlark.String)), kv[1]
		if !strings.HasPrefix(k, "_") {
			given[k] = v
			continue
		}
		wrong := func(want string) error { return fmt.Errorf("%s: %s: want %s, got %s", o.Name(), k, want, v) }
		switch k {
		case "_timeout":
			s, ok := v.(starlark.String)
			if !ok {
				return opt, nil, wrong("a duration")
			}
			d, err := ParseDuration(string(s))
			if err != nil {
				return opt, nil, fmt.Errorf("%s: %s: %w", o.Name(), k, err)
			}
			opt.timeout = d
		case "_become":
			if o.Desc.GetKind() != pluginv1.OperationKind_OPERATION_KIND_TARGET {
				return opt, nil, fmt.Errorf("%s: _become is for operations on hosts", o.Name())
			}
			switch x := v.(type) {
			case starlark.Bool:
				if !bool(x) && o.Desc.GetRequiresBecome() {
					return opt, nil, fmt.Errorf("%s: the operation needs _become", o.Name())
				}
				opt.become = ""
				if x {
					opt.become = "root"
				}
			case starlark.String:
				if !userName.MatchString(string(x)) {
					return opt, nil, wrong("a user name")
				}
				opt.become = string(x)
			default:
				return opt, nil, wrong("True, False or a user name")
			}
		case "_name":
			s, ok := v.(starlark.String)
			if !ok {
				return opt, nil, wrong("a string")
			}
			opt.name = string(s)
		case "_check":
			b, ok := v.(starlark.Bool)
			if !ok {
				return opt, nil, wrong("True or False")
			}
			if b {
				return opt, nil, fmt.Errorf("%s: _check: check mode is not available yet", o.Name())
			}
		default:
			return opt, nil, fmt.Errorf("%s: unknown option %s (_become, _check, _name, _timeout)", o.Name(), k)
		}
	}
	return opt, given, nil
}

// call is the builtin namespace.name(...) of spec §6: it validates the
// arguments, runs the operation through the scheduler and returns a Result.
func (o *Operation) call(thr *starlark.Thread, _ *starlark.Builtin, args starlark.Tuple, kwargs []starlark.Tuple) (starlark.Value, error) {
	tk, ctx, err := taskOf(thr)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", o.Name(), err)
	}
	r := runtimeOf(thr)
	opt, given, err := o.split(kwargs)
	if err != nil {
		return nil, err
	}
	var (
		host *Host
		ep   *Endpoint
		want string
	)
	switch o.Desc.GetKind() {
	case pluginv1.OperationKind_OPERATION_KIND_TARGET:
		want = "a host"
		if len(args) == 1 {
			host, _ = args[0].(*Host)
		}
	case pluginv1.OperationKind_OPERATION_KIND_API:
		want = "an endpoint"
		if len(args) == 1 {
			ep, _ = args[0].(*Endpoint)
		}
	}
	switch {
	case want == "" && len(args) > 0:
		return nil, fmt.Errorf("%s: arguments are given by name", o.Name())
	case want != "" && len(args) != 1:
		return nil, fmt.Errorf("%s: want %s and then arguments by name, got %d positional arguments", o.Name(), want, len(args))
	case want != "" && host == nil && ep == nil:
		return nil, fmt.Errorf("%s: want %s, got %s", o.Name(), want, args[0].Type())
	case ep != nil && (ep.op.Plugin != o.Plugin || ep.op.Desc.GetNamespace() != o.Desc.GetNamespace()):
		return nil, fmt.Errorf("%s: the endpoint was made by %s", o.Name(), ep.op.Name())
	}
	in, err := o.in.build(given, o.Name())
	if err != nil {
		return nil, err
	}
	if o.Desc.GetKind() == pluginv1.OperationKind_OPERATION_KIND_CONNECT {
		name := opt.name
		if name == "" {
			name = o.Desc.GetNamespace()
		}
		return &Endpoint{op: o, name: name, id: fmt.Sprintf("%s-%d", o.Desc.GetNamespace(), r.lastEndpoint.Add(1)), in: in}, nil
	}

	scope := Scope{TaskID: tk.ID(), Op: o.Name(), Become: opt.become}
	if host != nil {
		scope.Host = host.h
	}
	v, err := tk.Op(ctx, sched.Call{Host: scope.Host, Op: o.Name(), Shared: o.Desc.GetHostConcurrent(), Timeout: opt.timeout}, func(ctx context.Context) (any, error) {
		return o.step(ctx, r, scope, host, ep, in, opt.name)
	})
	if err != nil {
		return nil, err
	}
	return v.(starlark.Value), nil
}

// answer is what an operation did.
type answer struct {
	changed bool
	diff    string
	out     *Record
}

// step runs the operation between its two events.
func (o *Operation) step(ctx context.Context, r *runtime, scope Scope, host *Host, ep *Endpoint, in *Record, label string) (starlark.Value, error) {
	hostName, hostValue := "-", starlark.Value(starlark.None)
	if host != nil {
		hostName, hostValue = host.h.Name, host
	}
	args, err := FromStarlark(in, MaskSecrets)
	if err != nil {
		return nil, fmt.Errorf("%s%w", o.Name(), prefixed(err))
	}
	attrsOf := func(more map[string]any) map[string]any {
		m := map[string]any{"op": o.Name(), "host": hostName, "plugin": o.Plugin}
		if label != "" {
			m["name"] = label
		}
		if ep != nil {
			m["endpoint"] = ep.name
		}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	r.emit(scope.TaskID, event.OpStart, attrsOf(map[string]any{"args": args}))
	start := time.Now()
	a, err := o.run(ctx, r, scope, ep, in)
	took := time.Since(start)
	end := map[string]any{"ok": err == nil, "duration_ms": took.Milliseconds()}
	if err != nil {
		kind := "error"
		var oe *OpError
		if errors.As(err, &oe) {
			oe.Host = strings.TrimPrefix(hostName, "-")
			oe.Op = o.Name()
			kind = oe.Kind
		}
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			kind, end["state_unknown"] = "timeout", true
		case ctx.Err() != nil:
			kind, end["state_unknown"] = "cancelled", true
		}
		end["error"], end["error_kind"] = err.Error(), kind
		r.emit(scope.TaskID, event.OpEnd, attrsOf(end))
		return nil, err
	}
	end["changed"], end["skipped"] = a.changed, false
	if a.diff != "" {
		end["diff"] = a.diff
	}
	if end["out"], err = FromStarlark(a.out, MaskSecrets); err != nil {
		end["out"] = a.out.String()
	}
	r.emit(scope.TaskID, event.OpEnd, attrsOf(end))
	return attrs(resultType, map[string]starlark.Value{
		"ok":       starlark.True,
		"changed":  starlark.Bool(a.changed),
		"skipped":  starlark.False,
		"out":      a.out,
		"diff":     starlark.String(a.diff),
		"error":    starlark.None,
		"duration": starlark.String(took.Round(time.Millisecond).String()),
		"host":     hostValue,
		"op":       starlark.String(o.Name()),
	}), nil
}

// run is the lifecycle of spec §6: resolve the secrets, check, apply if a
// change is due, validate the output.
func (o *Operation) run(ctx context.Context, r *runtime, scope Scope, ep *Endpoint, in *Record) (*answer, error) {
	args, secrets, err := r.arguments(ctx, in)
	if err != nil {
		return nil, err
	}
	req := &pluginv1.CallRequest{Operation: o.Name(), Args: args, Secrets: secrets}
	if scope.Host != nil {
		req.Host = scope.Host.Name
	}
	if ep != nil {
		if err := ep.open(ctx, r); err != nil {
			return nil, err
		}
		req.EndpointId = ep.id
	}
	call := func(apply bool) (*pluginv1.CallResponse, error) {
		resp, err := o.provider.Call(ctx, scope, apply, req)
		if err != nil {
			return nil, &OpError{Kind: KindPlugin, Message: fmt.Sprintf("plugin %s: %v", o.Plugin, err)}
		}
		for _, v := range resp.GetSecrets() {
			r.hide(v)
		}
		if e := resp.GetError(); e != nil {
			kind := e.GetKind()
			if !identifier(kind) {
				kind = "error"
			}
			return nil, &OpError{Kind: kind, Message: e.GetMessage()}
		}
		return resp, nil
	}
	a := &answer{changed: true}
	var resp *pluginv1.CallResponse
	if o.Desc.GetIdempotent() && !o.Desc.GetFusedCheck() {
		if resp, err = call(false); err != nil {
			return nil, err
		}
		a.changed, a.diff = resp.GetChanged(), resp.GetDiff()
		req.Plan = resp
	}
	if a.changed {
		if resp, err = call(true); err != nil {
			return nil, err
		}
		if o.Desc.GetFusedCheck() {
			a.changed = resp.GetChanged()
		}
		if d := resp.GetDiff(); d != "" {
			a.diff = d
		}
	}
	if a.out, err = unwireRecord(o.out, resp.GetOutput(), resp.GetSecrets()); err != nil {
		return nil, &OpError{Kind: KindContract, Message: fmt.Sprintf("plugin %s broke its contract: output: %v", o.Plugin, err)}
	}
	return a, nil
}

// arguments converts a validated record for a plugin, with its secrets
// resolved: a plugin never sees a reference.
func (r *runtime) arguments(ctx context.Context, in *Record) (*pluginv1.Map, map[string][]byte, error) {
	refs := map[string]*Secret{}
	m, err := wireRecord(in, "", refs)
	if err != nil {
		return nil, nil, err
	}
	values := make(map[string][]byte, len(refs))
	for at, s := range refs {
		if values[at], err = r.reveal(ctx, s); err != nil {
			return nil, nil, &OpError{Kind: KindSecret, Message: fmt.Sprintf("%s: %v", at, err)}
		}
	}
	return m, values, nil
}

// Endpoint is a connection to an API (spec §6), opened by the first
// operation on it. It shows its plugin and name only.
type Endpoint struct {
	op   *Operation
	name string
	id   string
	in   *Record

	mu      sync.Mutex
	opened  bool
	attempt *attempt // the Connect in flight
}

type attempt struct {
	done chan struct{}
	err  error
}

var (
	_ starlark.HasAttrs   = (*Endpoint)(nil)
	_ starlark.Comparable = (*Endpoint)(nil)
)

func (e *Endpoint) String() string        { return fmt.Sprintf("endpoint(%q)", e.name) }
func (e *Endpoint) Type() string          { return "endpoint" }
func (e *Endpoint) Freeze()               {}
func (e *Endpoint) Truth() starlark.Bool  { return true }
func (e *Endpoint) Hash() (uint32, error) { return 0, errors.New("an endpoint cannot be hashed") }
func (e *Endpoint) AttrNames() []string   { return []string{"name", "plugin"} }

func (e *Endpoint) Attr(name string) (starlark.Value, error) {
	switch name {
	case "name":
		return starlark.String(e.name), nil
	case "plugin":
		return starlark.String(e.op.Plugin), nil
	}
	return nil, nil
}

// CompareSameType refuses: endpoints have no order and no equality.
func (e *Endpoint) CompareSameType(syntax.Token, starlark.Value, int) (bool, error) {
	return false, errors.New("endpoints cannot be compared")
}

// open connects the endpoint unless it is connected. Calls that arrive
// while one is connecting wait for it and share its outcome; after a
// failure, the next call tries again.
func (e *Endpoint) open(ctx context.Context, r *runtime) error {
	e.mu.Lock()
	if e.opened {
		e.mu.Unlock()
		return nil
	}
	if a := e.attempt; a != nil {
		e.mu.Unlock()
		select {
		case <-a.done:
			return a.err
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
	a := &attempt{done: make(chan struct{})}
	e.attempt = a
	e.mu.Unlock()

	if err := e.connect(ctx, r); err != nil {
		a.err = &OpError{Kind: KindEndpoint, Message: fmt.Sprintf("endpoint %s: %v", e.name, err)}
	} else {
		r.mu.Lock()
		r.endpoints = append(r.endpoints, e)
		r.mu.Unlock()
	}
	e.mu.Lock()
	e.opened, e.attempt = a.err == nil, nil
	e.mu.Unlock()
	close(a.done)
	return a.err
}

func (e *Endpoint) connect(ctx context.Context, r *runtime) error {
	config, secrets, err := r.arguments(ctx, e.in)
	if err != nil {
		return err
	}
	return e.op.provider.Connect(ctx, &pluginv1.ConnectRequest{Namespace: e.op.Desc.GetNamespace(), EndpointId: e.id, Config: config, Secrets: secrets})
}

// closeEndpoints ends the sessions of a run, whatever ended the run.
func (r *runtime) closeEndpoints(ctx context.Context) {
	r.mu.Lock()
	open := slices.Clone(r.endpoints)
	r.mu.Unlock()
	if len(open) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTimeout)
	defer cancel()
	for _, e := range open {
		if err := e.op.provider.Disconnect(ctx, e.id); err != nil {
			r.emit("", event.Warn, map[string]any{"msg": "cannot close endpoint", "endpoint": e.name, "error": err.Error()})
		}
	}
}
