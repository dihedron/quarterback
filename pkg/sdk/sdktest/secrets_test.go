package sdktest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/sidera/pkg/sdk"
)

// source serves "toy": the value of x is v-x, its lease l-x; "deny" fails.
// A leaky source puts the value in its errors and its logs.
type source struct{ leaky bool }

func (source) Backends() []string { return []string{"toy"} }

func (s source) Resolve(ctx context.Context, _, location string) ([]byte, string, error) {
	if location == "deny" {
		if s.leaky {
			return nil, "", sdk.Errorf("permission", "no access, unlike v-a")
		}
		return nil, "", sdk.Errorf("permission", "no access")
	}
	return []byte("v-" + location), "l-" + location, nil
}

func (s source) Release(context.Context, []string) error {
	if s.leaky {
		return sdk.Errorf("unavailable", "could not revoke v-b")
	}
	return nil
}

// recorder keeps the errors of a check that should fail.
type recorder struct {
	testing.TB
	errs []string
}

func (r *recorder) Errorf(f string, a ...any) { r.errs = append(r.errs, fmt.Sprintf(f, a...)) }
func (r *recorder) Helper()                   {}

var cases = []SecretCase{
	{Ref: "toy:a", Want: "v-a"},
	{Ref: "toy:b", Want: "v-b"},
	{Ref: "toy:deny", WantErr: "permission: no access"},
	{Ref: "toy:anything"}, // any value
}

func TestSecretSource(t *testing.T) {
	SecretSource(t, &sdk.Plugin{Name: "toy", Version: "0.1.0", Sidera: "[0.1.0,)", Secrets: source{}}, "", cases)
}

func TestSecretSourceLeaks(t *testing.T) {
	r := &recorder{TB: t}
	SecretSource(r, &sdk.Plugin{Name: "toy", Version: "0.1.0", Sidera: "[0.1.0,)", Secrets: source{leaky: true}}, "", cases)
	want := []string{"toy:deny: the error holds a value", "release: ", "an event of the plugin holds a value"}
	if len(r.errs) != len(want) {
		t.Fatalf("errors %q", r.errs)
	}
	for i, w := range want {
		if !strings.Contains(r.errs[i], w) {
			t.Errorf("error %d: %q, want %q", i, r.errs[i], w)
		}
	}
	r = &recorder{TB: t}
	SecretSource(r, &sdk.Plugin{Name: "toy", Version: "0.1.0", Sidera: "[0.1.0,)", Secrets: source{}}, "", []SecretCase{{Ref: "toy:a", Want: "v-x"}})
	if len(r.errs) != 1 || !strings.Contains(r.errs[0], "toy:a: got 3 bytes") {
		t.Fatalf("errors %q", r.errs)
	}
}

// prefixed serves "toy" with the prefix of its settings, a secret.
type prefixed struct{ prefix string }

func (*prefixed) Backends() []string { return []string{"toy"} }

func (p *prefixed) Resolve(_ context.Context, _, location string) ([]byte, string, error) {
	return []byte(p.prefix + location), "", nil
}

func (*prefixed) Release(context.Context, []string) error { return nil }

// The settings come from the project's sidera.yaml, their secrets resolved.
func TestSecretSourceSettings(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "sidera.yaml"), []byte("plugins:\n  toy:\n    prefix: env:SDKTEST_PREFIX\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SDKTEST_PREFIX", "p-")
	src := &prefixed{}
	type settings struct {
		Prefix sdk.Secret `sidera:"prefix,required"`
	}
	p := &sdk.Plugin{Name: "toy", Version: "0.1.0", Sidera: "[0.1.0,)", Secrets: src,
		Config: sdk.Settings[settings](func(_ context.Context, s settings) error { src.prefix = string(s.Prefix); return nil })}
	SecretSource(t, p, root, []SecretCase{{Ref: "toy:a", Want: "p-a"}})
}
