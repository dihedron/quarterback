//go:build lab

package lab

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/dihedron/sidera/internal/fleet"
	"github.com/dihedron/sidera/internal/plugin"
	"github.com/dihedron/sidera/internal/remote"
	"github.com/dihedron/sidera/internal/secret"
	pluginv1 "github.com/dihedron/sidera/pkg/plugin/v1"
	"github.com/dihedron/sidera/pkg/sdk"
)

// TestFleetSourceKeys: the keys a fleet source supplies are the only ones
// the host may present (spec §5 and §10). The source reads them through
// docker, as the lxd plugin reads them through LXD, never over SSH.
func TestFleetSourceKeys(t *testing.T) {
	l := start(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	wrong := string(ssh.MarshalAuthorizedKey(other))
	keys := map[string]string{}
	for family, id := range l.names {
		keys[family] = docker(t, "exec", id, "sh", "-c", "cat /etc/ssh/ssh_host_*_key.pub")
	}
	type none struct{}
	src := &sdk.Plugin{Name: "keys", Version: "0.0.1", Sidera: "[0.1.0,)",
		Fleet: sdk.FleetList[none](func(context.Context, none) (*sdk.Fleet, error) {
			f := &sdk.Fleet{}
			for family := range l.names {
				f.Hosts = append(f.Hosts,
					sdk.FleetHost{Name: family, Address: l.ip[family], User: "deploy", HostKeys: keys[family]},
					sdk.FleetHost{Name: family + "-wrong", Address: l.ip[family], User: "deploy", HostKeys: wrong})
			}
			return f, nil
		})}
	set, err := plugin.Embed(t.Context(), src, plugin.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer set.Close()
	b := fleet.NewBuilder()
	if err := set.List(t.Context(), b, "keys"); err != nil {
		t.Fatal(err)
	}
	fl, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	// no known host, and no trust on first use: only the supplied keys
	empty := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := remote.New(remote.Options{RunID: "keys", Identities: []string{l.key}, KnownHosts: []string{empty},
		Secret: func(context.Context, secret.Ref) ([]byte, error) { return nil, nil }})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for family := range l.names {
		t.Run(family, func(t *testing.T) {
			h := fl.Host(family)
			if h == nil || len(h.HostKeys) == 0 || h.HostKeysFrom != "plugin keys" {
				t.Fatalf("host %+v", h)
			}
			if _, err := p.Exec(t.Context(), h, "", &pluginv1.ExecRequest{Script: "true"}); err != nil {
				t.Errorf("with the supplied keys: %v", err)
			}
			if _, err := p.Exec(t.Context(), fl.Host(family+"-wrong"), "", &pluginv1.ExecRequest{Script: "true"}); kind(err) != remote.KindUnreachable {
				t.Errorf("with a wrong key: %v", err)
			}
		})
	}
}
