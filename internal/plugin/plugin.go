// Package plugin runs the plugins of a project (spec §9): the one embedded in
// the binary, over memory, and those sidera.lock pins, as child
// processes whose binary must match its hash. It serves the Executor and
// Events callbacks, through which alone a plugin reaches a host.
package plugin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/dihedron/sidera/internal/config"
	"github.com/dihedron/sidera/internal/event"
	"github.com/dihedron/sidera/internal/fleet"
	"github.com/dihedron/sidera/internal/lang"
	"github.com/dihedron/sidera/internal/secret"
	"github.com/dihedron/sidera/internal/std"
	pluginv1 "github.com/dihedron/sidera/pkg/plugin/v1"
	"github.com/dihedron/sidera/pkg/sdk"
)

const (
	startTimeout = 30 * time.Second // of a plugin: start, manifest and settings
	stopTimeout  = 5 * time.Second
	// finishTimeout bounds what plugins left for the end of the run.
	finishTimeout = time.Minute
	// stderrTail is how much of a plugin's stderr a failed start shows.
	stderrTail = 2 << 10
	// maxUnreachable bounds the reason a fleet source gives for a host it
	// cannot reach: it goes into every error on that host.
	maxUnreachable = 512
)

// Options configure the plugins of a run.
type Options struct {
	Root      string      // the project root, with the lockfile
	DataDir   string      // where plugins are installed; default DataDir()
	RunID     string      // empty outside a run
	RunDir    string      // the run record's directory, for what operations fetch
	Events    lang.Events // may be nil
	Transport Transport   // nil: hosts cannot be reached
	// Config holds the settings of the plugins; nil: none.
	Config *config.Config
	// Secret resolves a secret of the settings and registers the value with
	// the redactor.
	Secret func(context.Context, secret.Ref) ([]byte, error)
	// Manifests starts the plugins only as far as their manifests: without
	// settings, they describe their operations but run none.
	Manifests bool
	// Configure names the plugins configured all the same with Manifests:
	// course test reads the project through std.
	Configure []string
}

// Set is the running plugins and the registry of their operations.
type Set struct {
	*lang.Registry
	o       Options
	plugins []*Plugin
}

// Open starts the embedded plugin and every plugin the lockfile pins.
func Open(ctx context.Context, o Options) (_ *Set, err error) {
	lock, err := ReadLock(o.Root)
	if err != nil {
		return nil, err
	}
	if o.DataDir == "" && len(lock.Plugins) > 0 {
		if o.DataDir, err = DataDir(); err != nil {
			return nil, err
		}
	}
	s := &Set{o: o}
	defer func() {
		if err != nil {
			s.Close()
		}
	}()
	p, err := embedded(ctx, std.Plugin(std.Env{Version: stdVersion, Root: o.Root, RunDir: o.RunDir}), o)
	if err != nil {
		return nil, err
	}
	s.plugins = append(s.plugins, p)
	for _, pin := range lock.Plugins {
		p, err := start(ctx, pin, o)
		if err != nil {
			return nil, err
		}
		s.plugins = append(s.plugins, p)
	}
	if o.Config != nil {
		var names []string
		for _, p := range s.plugins {
			names = append(names, p.manifest.GetName())
		}
		if err := o.Config.Check(names); err != nil {
			return nil, err
		}
	}
	if err := s.register(); err != nil {
		return nil, err
	}
	return s, nil
}

// Embed runs p alone, over memory; the conformance harness of the SDK
// (pkg/sdk/sdktest) uses it.
func Embed(ctx context.Context, p *sdk.Plugin, o Options) (*Set, error) {
	pl, err := embedded(ctx, p, o)
	if err != nil {
		return nil, err
	}
	s := &Set{o: o, plugins: []*Plugin{pl}}
	if err := s.register(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Set) register() error {
	providers := make([]lang.Provider, len(s.plugins))
	for i, p := range s.plugins {
		providers[i] = p
	}
	var err error
	s.Registry, err = lang.NewRegistry(providers...)
	return err
}

// stdVersion is the version of the embedded plugin, which is the binary's:
// the number means nothing on its own.
const stdVersion = "0.0.0"

// Close runs what the plugins left for the end of the run and stops them.
func (s *Set) Close() {
	ctx, cancel := context.WithTimeout(context.Background(), finishTimeout)
	defer cancel()
	var wg sync.WaitGroup
	for _, p := range s.plugins {
		wg.Go(func() { p.back.finish(ctx) })
	}
	wg.Wait()
	for _, p := range s.plugins {
		wg.Go(p.close)
	}
	wg.Wait()
}

// Info identifies a running plugin, for the run record.
type Info struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
}

// Info lists the plugins; the embedded one has no version or hash of its own.
func (s *Set) Info() []Info {
	out := make([]Info, len(s.plugins))
	for i, p := range s.plugins {
		out[i] = Info{Name: p.manifest.GetName(), SHA256: p.hash}
		if p.hash != "" {
			out[i].Version = p.manifest.GetVersion()
		}
	}
	return out
}

// List adds the hosts that fleet plugin name finds to b.
func (s *Set) List(ctx context.Context, b *fleet.Builder, name string) error {
	i := slices.IndexFunc(s.plugins, func(p *Plugin) bool { return p.manifest.GetName() == name })
	if i < 0 {
		return fmt.Errorf("no plugin %q in %s", name, Lockfile)
	}
	p := s.plugins[i]
	if p.manifest.GetFleet() == nil {
		return fmt.Errorf("plugin %s is not a fleet source", name)
	}
	settings, refs, err := s.o.Config.Source(name, p.manifest.GetFleet())
	if err != nil {
		return err
	}
	secrets, err := s.o.reveal(ctx, refs)
	if err != nil {
		return err
	}
	r, err := pluginv1.NewFleetSourceClient(p.conn).List(ctx, &pluginv1.ListRequest{Config: settings, Secrets: secrets})
	if err != nil {
		return rpc(err)
	}
	for _, g := range r.GetGroups() {
		vars, err := lang.PlainMap(g.GetVars())
		if err != nil {
			return fmt.Errorf("group %s: %w", g.GetName(), err)
		}
		if err := b.AddGroup(g.GetName(), vars, fleet.Access{}); err != nil {
			return err
		}
	}
	for _, h := range r.GetHosts() {
		vars, err := lang.PlainMap(h.GetVars())
		if err != nil {
			return fmt.Errorf("host %s: %w", h.GetName(), err)
		}
		s := fleet.Spec{
			Name: h.GetName(), Address: h.GetAddress(), Port: int(h.GetPort()), User: h.GetUser(),
			Become: h.GetBecome(), Groups: h.GetGroups(), Vars: vars,
		}
		if u := h.GetUnreachable(); u != "" {
			if s.Address != "" || len(u) > maxUnreachable {
				return fmt.Errorf("plugin %s: host %s: unreachable needs no address and at most %d bytes", name, h.GetName(), maxUnreachable)
			}
			s.Unreachable = "plugin " + name + ": " + u
		}
		if h.GetHostKeys() != "" {
			if s.HostKeys, err = fleet.ParseHostKeys(h.GetHostKeys()); err != nil {
				return fmt.Errorf("plugin %s: host %s: %w", name, h.GetName(), err)
			}
			s.HostKeysFrom = "plugin " + name
		}
		if err := b.AddHost(s); err != nil {
			return err
		}
	}
	return nil
}

// Plugin is a running plugin.
type Plugin struct {
	manifest *pluginv1.Manifest
	hash     string
	conn     grpc.ClientConnInterface
	client   pluginv1.ProviderClient
	back     *callbacks
	stop     func()
}

var _ lang.Provider = (*Plugin)(nil)

func newCallbacks(name string, o Options) *callbacks {
	c := &callbacks{plugin: name, transport: o.Transport, events: o.Events, grants: map[string]*grant{}}
	if c.transport == nil {
		c.transport = noTransport{}
	}
	return c
}

// embedded runs p over memory.
func embedded(ctx context.Context, p *sdk.Plugin, o Options) (*Plugin, error) {
	back := newCallbacks(p.Name, o)
	conn, stop, err := sdk.InProcess(p, back, back)
	if err != nil {
		return nil, err
	}
	pl := &Plugin{conn: conn, client: pluginv1.NewProviderClient(conn), back: back, stop: stop}
	if err := pl.setUp(ctx, o, 0); err != nil {
		stop()
		return nil, fmt.Errorf("plugin %s: %w", p.Name, err)
	}
	return pl, nil
}

// wired is the engine's end of a plugin's connection.
type wired struct {
	goplugin.NetRPCUnsupportedPlugin
	back *callbacks
}

type link struct {
	conn *grpc.ClientConn
	id   uint32 // of the callbacks on the broker
}

func (w *wired) GRPCServer(*goplugin.GRPCBroker, *grpc.Server) error {
	return errors.New("the engine is not a plugin")
}

func (w *wired) GRPCClient(_ context.Context, b *goplugin.GRPCBroker, conn *grpc.ClientConn) (any, error) {
	id := b.NextId()
	go b.AcceptAndServe(id, func(opts []grpc.ServerOption) *grpc.Server {
		s := grpc.NewServer(append(opts, grpc.MaxRecvMsgSize(sdk.MaxMessage))...)
		pluginv1.RegisterExecutorServer(s, w.back)
		pluginv1.RegisterEventsServer(s, w.back)
		return s
	})
	return &link{conn: conn, id: id}, nil
}

// lastBytes keeps the end of what is written to it.
type lastBytes struct {
	mu sync.Mutex
	b  []byte
}

func (l *lastBytes) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.b = append(l.b, p...)
	if n := len(l.b) - stderrTail; n > 0 {
		l.b = bytes.Clone(l.b[n:])
	}
	return len(p), nil
}

func (l *lastBytes) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(string(l.b))
}

// start runs a pinned plugin. The binary must match its hash, and its
// manifest the name and version of the pin.
func start(ctx context.Context, pin Pin, o Options) (*Plugin, error) {
	fail := func(err error) (*Plugin, error) {
		return nil, fmt.Errorf("plugin %s %s: %w", pin.Name, pin.Version, err)
	}
	want, ok := pin.SHA256[Platform]
	if !ok {
		return fail(fmt.Errorf("not pinned for %s: install it, then run \"sidera plugin lock\"", Platform))
	}
	path := Binary(o.DataDir, pin.Name, pin.Version)
	have, err := Hash(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fail(errors.New("not installed: run \"sidera plugin install\""))
	}
	if err != nil {
		return fail(err)
	}
	if have != want {
		return fail(fmt.Errorf("the binary does not match %s (SHA-256 %s, pinned %s): %s", Lockfile, have, want, path))
	}
	sum, err := hex.DecodeString(want)
	if err != nil {
		return fail(err)
	}

	back := newCallbacks(pin.Name, o)
	stderr := &lastBytes{}
	cmd := exec.Command(path) //nolint:gosec // the path is built from the checked pin, and the hash is checked
	cmd.Dir = o.Root          // where the paths of project_file arguments start
	client := goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig:  sdk.Handshake,
		Plugins:          goplugin.PluginSet{sdk.PluginKey: &wired{back: back}},
		Cmd:              cmd,
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolGRPC},
		// again at the moment it starts
		SecureConfig: &goplugin.SecureConfig{Checksum: sum, Hash: sha256.New()},
		AutoMTLS:     true,
		SkipHostEnv:  true, // the operator's environment may hold secrets
		StartTimeout: startTimeout,
		Stderr:       stderr,
		Logger:       hclog.NewNullLogger(),
	})
	failed := func(err error) (*Plugin, error) {
		client.Kill()
		if s := stderr.String(); s != "" {
			err = fmt.Errorf("%w; it said: %s", err, s)
		}
		return fail(err)
	}
	proto, err := client.Client()
	if err != nil {
		return failed(err)
	}
	raw, err := proto.Dispense(sdk.PluginKey)
	if err != nil {
		return failed(err)
	}
	l := raw.(*link) // made by wired
	p := &Plugin{hash: want, conn: l.conn, client: pluginv1.NewProviderClient(l.conn), back: back, stop: client.Kill}
	if err := p.setUp(ctx, o, l.id); err != nil {
		return failed(err)
	}
	if n, v := p.manifest.GetName(), p.manifest.GetVersion(); n != pin.Name || v != pin.Version {
		return failed(fmt.Errorf("the binary says it is %s %s", n, v))
	}
	return p, nil
}

// reveal resolves the secrets of a plugin's settings.
func (o Options) reveal(ctx context.Context, refs map[string]secret.Ref) (map[string][]byte, error) {
	out := make(map[string][]byte, len(refs))
	for at, r := range refs {
		if o.Secret == nil {
			return nil, fmt.Errorf("%s: secret %s cannot be read here", at, r)
		}
		v, err := o.Secret(ctx, r)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", at, err)
		}
		out[at] = v
	}
	return out, nil
}

// setUp reads the manifest and configures the plugin.
func (p *Plugin) setUp(ctx context.Context, o Options, callback uint32) error {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	var err error
	if p.manifest, err = p.client.GetManifest(ctx, &pluginv1.GetManifestRequest{}); err != nil {
		return rpc(err)
	}
	if o.Manifests && !slices.Contains(o.Configure, p.manifest.GetName()) {
		return nil
	}
	settings, refs, err := o.Config.Plugin(p.manifest.GetName(), p.manifest.GetConfig())
	if err != nil {
		return err
	}
	secrets, err := o.reveal(ctx, refs)
	if err != nil {
		return err
	}
	_, err = p.client.Configure(ctx, &pluginv1.ConfigureRequest{RunId: o.RunID, CallbackId: callback, Config: settings, Secrets: secrets})
	return rpc(err)
}

func (p *Plugin) close() {
	ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	// best effort: the process is stopped next, whatever it answers
	_, _ = p.client.Shutdown(ctx, &pluginv1.ShutdownRequest{})
	p.stop()
}

// rpc strips the gRPC wording from an error.
func rpc(err error) error {
	if err == nil {
		return nil
	}
	s, _ := status.FromError(err)
	return fmt.Errorf("%s (%s)", s.Message(), s.Code())
}

// settle waits for the deadline of ctx if err says that it has passed. The
// plugin has a timer of its own, which may fire a moment earlier; whoever asks
// ctx next must hear of a timeout, not of a failure.
func settle(ctx context.Context, err error) {
	d, ok := ctx.Deadline()
	if ok && status.Code(err) == codes.DeadlineExceeded && time.Until(d) < time.Second {
		<-ctx.Done()
	}
}

// Describe lists the settings of every plugin.
func (s *Set) Describe() ([]config.Setting, error) {
	var out []config.Setting
	for _, p := range s.plugins {
		m := p.manifest
		ss, err := s.o.Config.Describe(m.GetName(), m.GetConfig(), m.GetFleet())
		if err != nil {
			return nil, err
		}
		out = append(out, ss...)
	}
	return out, nil
}

// Manifest is what the plugin exports.
func (p *Plugin) Manifest() *pluginv1.Manifest { return p.manifest }

// Call runs Check or Apply under a handle that dies with it.
func (p *Plugin) Call(ctx context.Context, s lang.Scope, apply bool, req *pluginv1.CallRequest) (*pluginv1.CallResponse, error) {
	handle, revoke := p.back.grant(ctx, s)
	defer revoke()
	req.Handle = handle
	f := p.client.Check
	if apply {
		f = p.client.Apply
	}
	resp, err := f(ctx, req)
	if err != nil {
		settle(ctx, err)
		return nil, rpc(err)
	}
	return resp, nil
}

// Connect opens an endpoint.
func (p *Plugin) Connect(ctx context.Context, req *pluginv1.ConnectRequest) error {
	r, err := p.client.Connect(ctx, req)
	if err != nil {
		settle(ctx, err)
		return rpc(err)
	}
	if e := r.GetError(); e != nil {
		return errors.New(e.GetMessage())
	}
	return nil
}

// Disconnect closes an endpoint.
func (p *Plugin) Disconnect(ctx context.Context, id string) error {
	_, err := p.client.Disconnect(ctx, &pluginv1.DisconnectRequest{EndpointId: id})
	return rpc(err)
}

// releaseTimeout bounds the release of a run's leases.
const releaseTimeout = 30 * time.Second

// sourceOf is the plugin that serves a backend of secrets, or nil.
func (s *Set) sourceOf(backend string) *Plugin {
	name, ok := s.SecretBackends()[backend]
	if !ok {
		return nil
	}
	for _, p := range s.plugins {
		if p.manifest.GetName() == name {
			return p
		}
	}
	return nil
}

// ResolveSecret asks the plugin that serves r's backend for its value
// (.specs/sidera-secret-sources.md §3). It is the Source of a secret.Run.
func (s *Set) ResolveSecret(ctx context.Context, r secret.Ref) ([]byte, string, error) {
	p := s.sourceOf(r.Backend)
	if p == nil {
		return nil, "", fmt.Errorf("no plugin in %s resolves %q; install one that does, such as sidera-%s-plugin", Lockfile, r.Backend, r.Backend)
	}
	res, err := pluginv1.NewSecretSourceClient(p.conn).Resolve(ctx, &pluginv1.ResolveRequest{Backend: r.Backend, Location: r.Location, RunId: s.o.RunID})
	if err != nil {
		settle(ctx, err)
		if ctx.Err() != nil {
			return nil, "", fmt.Errorf("plugin %s: %w", p.manifest.GetName(), ctx.Err())
		}
		var e *sdk.Error
		if errors.As(sdk.FromStatus(err), &e) && e.Kind != "" {
			return nil, "", fmt.Errorf("plugin %s: %s: %s", p.manifest.GetName(), e.Kind, e.Message)
		}
		return nil, "", fmt.Errorf("plugin %s: %w", p.manifest.GetName(), rpc(err))
	}
	return res.GetValue(), res.GetLease(), nil
}

// ReleaseSecrets lets the plugins go of a run's leases, by backend, with a
// context of its own: it runs when the run has ended, however it ended. A
// failure is a warning naming the backend and the count, never a lease.
func (s *Set) ReleaseSecrets(leases map[string][]string) {
	ctx, cancel := context.WithTimeout(context.Background(), releaseTimeout)
	defer cancel()
	for _, b := range slices.Sorted(maps.Keys(leases)) {
		l := leases[b]
		var err error
		if p := s.sourceOf(b); p == nil {
			err = errors.New("no plugin serves it")
		} else if _, rerr := pluginv1.NewSecretSourceClient(p.conn).Release(ctx, &pluginv1.ReleaseRequest{Leases: l}); rerr != nil {
			err = sdk.FromStatus(rerr)
		}
		if err != nil && s.o.Events != nil {
			_ = s.o.Events.Emit("", event.Warn, map[string]any{"msg": fmt.Sprintf("secret backend %s: %d leases not released: %v", b, len(l), err), "backend": b})
		}
	}
}
