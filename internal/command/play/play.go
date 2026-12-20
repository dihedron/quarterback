// Package play is the play object of the command line (spec §13):
// sidereal play run | lint. A play is an entry module and the function it
// names (main unless given after a colon).
package play

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/dihedron/sidereal/internal/config"
	"github.com/dihedron/sidereal/internal/event"
	"github.com/dihedron/sidereal/internal/exitcode"
	"github.com/dihedron/sidereal/internal/inventory"
	"github.com/dihedron/sidereal/internal/lang"
	"github.com/dihedron/sidereal/internal/output"
	"github.com/dihedron/sidereal/internal/plugin"
	"github.com/dihedron/sidereal/internal/record"
	"github.com/dihedron/sidereal/internal/redact"
	"github.com/dihedron/sidereal/internal/remote"
	"github.com/dihedron/sidereal/internal/sched"
	"github.com/dihedron/sidereal/internal/secret"
	"github.com/dihedron/sidereal/pkg/metadata"
)

// Stdout is where the commands print; tests replace it.
var Stdout io.Writer = os.Stdout

// Play groups the verbs on plays.
type Play struct {
	Run  Run  `command:"run" description:"Run a play"`
	Lint Lint `command:"lint" description:"Load a play and check it without running it"`
}

// Target is the play a verb acts on.
type Target struct {
	Args struct {
		Play string `positional-arg-name:"FILE[:ENTRY]" description:"Entry module, and the function to run (default main)" required:"yes"`
	} `positional-args:"yes" required:"yes"`
}

// split separates FILE[:ENTRY]: the entry follows the last colon when it is
// an identifier.
func (t Target) split() (string, string) {
	s := t.Args.Play
	if i := strings.LastIndexByte(s, ':'); i > 0 && identifier(s[i+1:]) {
		return s[:i], s[i+1:]
	}
	return s, lang.DefaultEntry
}

func identifier(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if c != '_' && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// Sources are the options that build the inventory.
type Sources struct {
	Inventory []string `short:"i" long:"inventory" description:"Inventory file, or plugin:NAME for an inventory plugin; repeatable, merged in order (default: those of sidereal.yaml, or inventory.star in the project root)" value-name:"SOURCE"`
	Limit     string   `long:"limit" description:"Selection that narrows every selection the play makes" value-name:"EXPR"`
	MaxSteps  uint64   `long:"max-steps" description:"Step budget of each Starlark thread" default:"10000000"`
}

// build loads the inventory of a project.
func (s Sources) build(ctx context.Context, cfg *config.Config, plugins *plugin.Set) (*inventory.Inventory, []string, error) {
	files := cfg.Sources(s.Inventory)
	inv, err := lang.LoadInventorySources(files, s.MaxSteps, func(b *inventory.Builder, name string) error {
		return plugins.List(ctx, b, name)
	})
	if err != nil {
		return nil, nil, err
	}
	if s.Limit != "" {
		if inv, err = inv.Limit(s.Limit); err != nil {
			return nil, nil, err
		}
	}
	return inv, files, nil
}

// Run runs a play.
type Run struct {
	Target
	Sources
	Params    []string `short:"p" long:"param" description:"Parameter of the play; repeatable" value-name:"NAME=VALUE"`
	Check     bool     `long:"check" description:"Predict changes, make none (not available yet)"`
	Forks     *int     `long:"forks" description:"Operations running at once, across the run (default: sidereal.yaml, or 50)"`
	Timeout   string   `long:"timeout" description:"Deadline of the run (default: sidereal.yaml, or 4h)"`
	OpTimeout string   `long:"op-timeout" description:"Deadline of an operation that sets none (default: sidereal.yaml, or 10m)"`
	AcceptNew bool     `long:"accept-new-hostkeys" description:"Accept and record the SSH key of a host that has none in known_hosts yet"`
	NoLease   bool     `long:"no-lease" description:"Do not take the lease that keeps other runs off the hosts"`
	Dir       string   `long:"dir" description:"Directory of the run records" default:".sidereal/runs"`
	Output    string   `long:"output" short:"o" description:"Rendering: human, plain or json (default: human on a terminal, plain elsewhere)" choice:"human" choice:"plain" choice:"json"`
}

// usage makes err an exit with status 3.
func usage(err error) error { return exitcode.With(exitcode.Usage, err) }

// Execute runs the play; the exit status follows spec §11.
func (c *Run) Execute([]string) error {
	if c.Check {
		return usage(errors.New("check mode is not available yet"))
	}
	params, err := parseParams(c.Params)
	if err != nil {
		return usage(err)
	}
	file, entry := c.split()
	root, err := plugin.Root(filepath.Dir(file))
	if err != nil {
		return usage(err)
	}
	cfg, err := config.Load(root)
	if err != nil {
		return usage(err)
	}
	if err := c.override(cfg); err != nil {
		return usage(err)
	}
	sink, err := output.New(c.Output, Stdout)
	if err != nil {
		return usage(err)
	}

	start := time.Now()
	runID, err := event.NewRunID(start)
	if err != nil {
		return err
	}
	rec, err := record.Create(c.Dir, runID)
	if err != nil {
		return err
	}
	red := redact.New()
	bus := event.NewBus(runID, red, time.Now, rec, sink)
	_ = bus.Emit("", event.RunStart, map[string]any{
		"play":       file + ":" + entry,
		"mode":       "apply",
		"params":     params,
		"limit":      c.Limit,
		"state":      "none",
		"forks":      cfg.Forks,
		"engine":     version(),
		"timeout":    cfg.Timeout.String(),
		"op_timeout": cfg.OpTimeout.String(),
	})
	code, value, runErr := c.run(bus, red, rec, cfg, root, runID, file, entry, params)
	end := map[string]any{"exit_code": code, "duration_ms": time.Since(start).Milliseconds()}
	if value != nil {
		end["main"] = value
	}
	if runErr != nil {
		end["error"] = runErr.Error()
	}
	_ = bus.Emit("", event.RunEnd, end)
	if err := bus.Close(); err != nil {
		return err
	}
	if code == exitcode.OK {
		return nil
	}
	// main prints it: a plugin's message may quote a secret
	return exitcode.With(code, errors.New(red.String(runErr.Error())))
}

// override puts the options given in place of the settings of the project.
func (c *Run) override(cfg *config.Config) error {
	for _, d := range []struct {
		option, value string
		to            *time.Duration
	}{{"--timeout", c.Timeout, &cfg.Timeout}, {"--op-timeout", c.OpTimeout, &cfg.OpTimeout}} {
		if d.value == "" {
			continue
		}
		v, err := lang.ParseDuration(d.value)
		if err != nil {
			return fmt.Errorf("%s: %w", d.option, err)
		}
		*d.to = v
	}
	if c.Forks != nil {
		if *c.Forks < 1 {
			return fmt.Errorf("--forks %d: must be 1 or more", *c.Forks)
		}
		cfg.Forks = *c.Forks
	}
	return nil
}

func (c *Run) run(bus *event.Bus, red *redact.Redactor, rec *record.Writer, cfg *config.Config, root, runID, file, entry string, params map[string]string) (code int, result any, runErr error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
	defer cancel()
	// every secret the engine reads is masked before anything uses it
	resolver := secret.Resolver{Root: root}
	reveal := func(ctx context.Context, r secret.Ref) ([]byte, error) {
		v, err := resolver.Resolve(ctx, r)
		if err == nil {
			red.Add(string(v))
		}
		return v, err
	}
	hosts, err := remote.New(remote.Options{
		RunID: runID, User: cfg.SSH.User, Identities: cfg.SSH.Identities, KnownHosts: cfg.SSH.KnownHosts,
		ConnectTimeout: cfg.SSH.ConnectTimeout, AcceptNew: c.AcceptNew, NoLease: c.NoLease,
		Agent: os.Getenv("SSH_AUTH_SOCK"), Secret: reveal, Events: bus,
	})
	if err != nil {
		return exitcode.Usage, nil, err
	}
	defer hosts.Close()
	plugins, err := plugin.Open(ctx, plugin.Options{Root: root, RunDir: filepath.Join(c.Dir, runID), RunID: runID, Events: bus, Transport: hosts, Config: cfg, Secret: reveal})
	if err != nil {
		return exitcode.Usage, nil, err
	}
	defer plugins.Close()
	inv, sources, err := c.build(ctx, cfg, plugins)
	if err != nil {
		return exitcode.Usage, nil, err
	}
	_ = bus.Emit("", event.InventoryBuilt, map[string]any{"hosts": inv.All().Len(), "groups": inv.Groups(), "sources": sources, "limit": inv.LimitExpr()})
	// Wait for runtime secret registration before writing any snapshot.
	defer func() {
		if err := snapshot(rec, red, inv, params, plugins.Info()); err != nil {
			if runErr == nil {
				code, result = exitcode.Failed, nil
			}
			runErr = errors.Join(runErr, err)
		}
	}()
	l, err := lang.NewLoader(lang.LoaderOptions{Root: root, Ops: plugins.Ops, MaxSteps: c.MaxSteps, Print: func(label, msg string) {
		_ = bus.Emit("", event.Log, map[string]any{"level": "info", "msg": msg, "module": label})
	}})
	if err != nil {
		return exitcode.Usage, nil, err
	}
	defer func() { _ = l.Close() }()
	p, err := lang.Load(l, file, entry)
	if err != nil {
		return exitcode.Usage, nil, err
	}
	v, err := p.Run(ctx, lang.RunOptions{
		RunID:     runID,
		Now:       time.Now(),
		Params:    params,
		Inventory: inv,
		Events:    bus,
		MaxSteps:  c.MaxSteps,
		Resolve:   reveal,
		Reach:     hosts.Wait,
		Protect:   red.Add,
		Sched:     sched.Options{Forks: cfg.Forks, OpTimeout: cfg.OpTimeout},
	})
	switch {
	case err == nil:
		return exitcode.OK, lang.Plain(v), nil
	case errors.Is(err, lang.ErrParams):
		return exitcode.Usage, nil, err
	case errors.Is(err, lang.ErrBudget):
		return exitcode.Aborted, nil, err
	case ctx.Err() != nil:
		return exitcode.Aborted, nil, fmt.Errorf("run stopped (%v): %w", context.Cause(ctx), err)
	default:
		return exitcode.Failed, nil, err
	}
}

// snapshot keeps the redacted inventory, parameters and plugins in the run record.
func snapshot(rec *record.Writer, red *redact.Redactor, inv *inventory.Inventory, params map[string]string, plugins []plugin.Info) error {
	cleanParams := make(map[string]string, len(params))
	for k, v := range params {
		cleanParams[k] = red.Field(k, v)
	}
	hosts := inv.Describe()
	for i := range hosts {
		for k, v := range hosts[i].Vars {
			v.Value = redactValue(red, k, v.Value)
			hosts[i].Vars[k] = v
		}
	}
	for name, v := range map[string]any{"inventory.json": hosts, "params.json": cleanParams, "plugins.json": plugins} {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		if err := rec.WriteFile(name, append(b, '\n')); err != nil {
			return err
		}
	}
	return nil
}

func redactValue(red *redact.Redactor, key string, v any) any {
	if _, isRef := v.(secret.Ref); isRef {
		return v
	}
	if red.Sensitive(key) {
		return redact.Mask
	}
	switch x := v.(type) {
	case string:
		return red.String(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = redactValue(red, key, e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = redactValue(red, k, e)
		}
		return out
	default:
		return v
	}
}

func version() string {
	if metadata.GitTag != "" {
		return metadata.GitTag
	}
	return "dev"
}

func parseParams(kvs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, kv := range kvs {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("-p %q: want name=value", kv)
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("-p %s given twice", k)
		}
		out[k] = v
	}
	return out, nil
}

// Lint loads a play and checks it without running it: the load graph, the
// entry function and the parameter declarations.
type Lint struct {
	Target
	MaxSteps uint64 `long:"max-steps" description:"Step budget of each module's top level" default:"10000000"`
}

// Execute loads the play and prints what it found.
func (c *Lint) Execute([]string) error {
	file, entry := c.split()
	root, err := plugin.Root(filepath.Dir(file))
	if err != nil {
		return usage(err)
	}
	plugins, err := plugin.Open(context.Background(), plugin.Options{Root: root, Manifests: true})
	if err != nil {
		return usage(err)
	}
	defer plugins.Close()
	l, err := lang.NewLoader(lang.LoaderOptions{Root: root, Ops: plugins.Ops, MaxSteps: c.MaxSteps})
	if err != nil {
		return usage(err)
	}
	defer func() { _ = l.Close() }()
	p, err := lang.Lint(l, file, entry)
	if err != nil {
		return usage(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s:%s: ok\n", p.Label, p.Entry)
	mods := l.Modules()
	sort.Strings(mods)
	fmt.Fprintf(&b, "modules: %s\n", strings.Join(mods, ", "))
	if p.Params != nil {
		for _, d := range p.Params.Describe() {
			def := "required"
			if d[2] != "" {
				def = "default " + d[2]
			}
			fmt.Fprintf(&b, "param %s: %s, %s", d[0], d[1], def)
			if d[3] != "" {
				fmt.Fprintf(&b, " (%s)", d[3])
			}
			b.WriteByte('\n')
		}
	}
	_, err = io.WriteString(Stdout, b.String())
	return err
}
