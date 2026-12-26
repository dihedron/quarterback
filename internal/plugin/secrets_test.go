package plugin

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/dihedron/sidera/internal/event"
	"github.com/dihedron/sidera/internal/redact"
	"github.com/dihedron/sidera/internal/secret"
	pluginv1 "github.com/dihedron/sidera/pkg/plugin/v1"
	"github.com/dihedron/sidera/pkg/sdk"
)

// toySource serves "toy": the value of x is v-x, its lease l-x; "deny"
// fails with permission, and "big" is too big.
type toySource struct {
	mu       sync.Mutex
	released []string
	closed   bool
}

func (s *toySource) Close(context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return nil
}

func (*toySource) Backends() []string { return []string{"toy"} }

func (*toySource) Resolve(_ context.Context, _, location string) ([]byte, string, error) {
	switch location {
	case "deny":
		return nil, "", sdk.Errorf("permission", "no access to %s", location)
	case "big":
		return make([]byte, sdk.MaxSecret+1), "", nil
	}
	return []byte("v-" + location), "l-" + location, nil
}

func (s *toySource) Release(_ context.Context, leases []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.released = append(s.released, leases...)
	return nil
}

func TestSecretSource(t *testing.T) {
	src := &toySource{}
	out := &sink{}
	bus := event.NewBus("20261219T080000Z-000000", redact.New(), nil, out)
	set, err := Embed(t.Context(), &sdk.Plugin{Name: "toyplugin", Version: "0.1.0", Sidera: "[0.1.0,)", Secrets: src}, Options{Events: bus})
	if err != nil {
		t.Fatal(err)
	}
	defer set.Close()
	if got := set.SecretBackends(); got["toy"] != "toyplugin" {
		t.Fatalf("backends %v", got)
	}
	ctx := t.Context()
	ref := func(s string) secret.Ref { r, _ := secret.Parse(s); return r }
	v, lease, err := set.ResolveSecret(ctx, ref("toy:a"))
	if err != nil || string(v) != "v-a" || lease != "l-a" {
		t.Fatalf("toy:a = %q, %q, %v", v, lease, err)
	}
	for r, want := range map[string]string{
		"toy:deny":  "plugin toyplugin: permission: no access to deny",
		"toy:big":   "plugin toyplugin: invalid_argument: the value is larger than 65536 bytes",
		"vault:x/y": `no plugin in sidera.lock resolves "vault"; install one that does, such as sidera-vault-plugin`,
	} {
		if _, _, err := set.ResolveSecret(ctx, ref(r)); err == nil || err.Error() != want {
			t.Errorf("%s: %v, want %q", r, err, want)
		}
	}
	// the SDK refuses a backend the plugin does not serve
	_, err = pluginv1.NewSecretSourceClient(set.sourceOf("toy").conn).Resolve(ctx, &pluginv1.ResolveRequest{Backend: "nope", Location: "x"})
	var e *sdk.Error
	if !errors.As(sdk.FromStatus(err), &e) || e.Kind != "invalid_argument" {
		t.Errorf("backend nope: %v", err)
	}
	set.ReleaseSecrets(map[string][]string{"toy": {"l-a", "l-b"}, "gone": {"l-c"}})
	if strings.Join(src.released, ",") != "l-a,l-b" {
		t.Fatalf("released %v", src.released)
	}
	set.Close()
	if !src.closed {
		t.Error("Close was not called at shutdown")
	}
	if w := out.text(); !strings.Contains(w, `secret backend gone: 1 leases not released: no plugin serves it`) {
		t.Fatalf("events %s", w)
	}
}

// A plugin that names a bad backend does not start.
func TestSecretSourceBackends(t *testing.T) {
	for _, b := range [][]string{{"env"}, {"Toy"}, {}, {"a", "a"}} {
		bad := &badBackends{names: b}
		if _, err := Embed(t.Context(), &sdk.Plugin{Name: "bad", Version: "0.1.0", Sidera: "[0.1.0,)", Secrets: bad}, Options{}); err == nil {
			t.Errorf("backends %q accepted", b)
		}
	}
}

type badBackends struct {
	toySource
	names []string
}

func (b *badBackends) Backends() []string { return b.names }
