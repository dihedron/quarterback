package plugin

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	showconfig "github.com/dihedron/quarterback/internal/command/config"
	"github.com/dihedron/quarterback/internal/command/inventory"
	"github.com/dihedron/quarterback/internal/command/operation"
	"github.com/dihedron/quarterback/internal/command/play"
	"github.com/dihedron/quarterback/internal/config"
	"github.com/dihedron/quarterback/internal/exitcode"
	"github.com/dihedron/quarterback/internal/plugin"
	"github.com/dihedron/quarterback/pkg/sdk"
)

type in struct {
	Text  string     `quarterback:"text,default=hi" doc:"what to\nsay"`
	Token sdk.Secret `quarterback:"token,required"`
}

type out struct {
	Text string `quarterback:"text"`
}

type settings struct {
	Prefix string     `quarterback:"prefix,required"`
	Key    sdk.Secret `quarterback:"key"`
}

type source struct {
	Host string `quarterback:"host,default=listed"`
}

// The test binary is the plugin too (see internal/plugin).
func TestMain(m *testing.M) {
	if os.Getenv(sdk.Handshake.MagicCookieKey) == "" {
		os.Exit(m.Run())
	}
	prefix := ""
	apply := func(_ sdk.Ctx, i in, _ sdk.Plan[out]) (out, error) {
		if i.Text == "fail" {
			return out{}, sdk.Errorf("denied", "bad token %s", string(i.Token))
		}
		return out{prefix + i.Text + " " + string(i.Token)}, nil
	}
	sdk.Serve(&sdk.Plugin{
		Config: sdk.Settings[settings](func(_ context.Context, s settings) error {
			prefix = s.Prefix + " " + string(s.Key) + " "
			return nil
		}),
		Name: "say", Version: "0.1.0",
		Inventory: sdk.InventoryList[source](func(_ context.Context, s source) (*sdk.Inventory, error) {
			return &sdk.Inventory{Hosts: []sdk.InventoryHost{{Name: s.Host, Address: "127.0.0.1", Port: 1}}}, nil
		}),
		Namespaces: []sdk.Namespace{{
			Name:    "say",
			Connect: sdk.Endpoint[int, struct{}]{Connect: func(context.Context, struct{}) (int, error) { return 0, nil }},
			Operations: []sdk.Operation{
				sdk.LocalOp[in, out]{Name: "say", Doc: "Say it", Timeout: time.Minute, Apply: apply},
				sdk.TargetOp[in, out]{Name: "there", RequiresBecome: true, HostConcurrent: true, Idempotent: true,
					Check: func(sdk.Ctx, sdk.Host, in) (sdk.Plan[out], error) { return sdk.Plan[out]{}, nil },
					Apply: func(sdk.Ctx, sdk.Host, in, sdk.Plan[out]) (out, error) { return out{}, nil }},
			},
		}},
	})
}

const site = `
load("@op//say", "say")
load("@op//cmd", "cmd")

PARAMS = params(text = param.string(default = "hello"))

def main(ctx):
    r = say.say(text = ctx.params.text, token = secret("env:QB_TEST_TOKEN"))
    return {"hosts": [h.name for h in ctx.inventory.all()], "text": r.out.text}

def reach(ctx):
    cmd.run(ctx.inventory.host("listed"), argv = ["true"])
`

// TestCommands walks through a project: install, list, show, run.
func TestCommands(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("QB_TEST_TOKEN", "t0k3n-value")
	var b bytes.Buffer
	Stdout, operation.Stdout, play.Stdout, inventory.Stdout, showconfig.Stdout = &b, &b, &b, &b, &b
	t.Cleanup(func() {
		Stdout, operation.Stdout, play.Stdout, inventory.Stdout, showconfig.Stdout = os.Stdout, os.Stdout, os.Stdout, os.Stdout, os.Stdout
	})
	type command interface{ Execute([]string) error }
	ok := func(c command, want ...string) {
		t.Helper()
		b.Reset()
		if err := c.Execute(nil); err != nil {
			t.Fatalf("%T: %v\n%s", c, err, b.String())
		}
		for _, w := range want {
			if !strings.Contains(b.String(), w) {
				t.Errorf("%T: no %q in\n%s", c, w, b.String())
			}
		}
	}
	fails := func(c command, code int, want string) {
		t.Helper()
		b.Reset()
		err := c.Execute(nil)
		if exitcode.Of(err) != code || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%T: %v (%d), want %s (%d)", c, err, exitcode.Of(err), want, code)
		}
	}
	install := func(name, file string) *Install {
		c := &Install{}
		c.Args.Plugin, c.Args.File = name, file
		return c
	}

	ok(&List{}, "std", "built in")
	fails(install("say", exe), exitcode.Usage, "want NAME@VERSION")
	fails(install("say@9.9.9", exe), exitcode.Failed, "says it is say 0.1.0")
	ok(install("say@0.1.0", exe), "installed say 0.1.0")
	ok(&List{}, "say", "0.1.0", "ok")
	ok(&Lock{}, "nothing to pin")
	if err := os.Remove(plugin.Lockfile); err != nil {
		t.Fatal(err)
	}
	lock := &Lock{}
	lock.Args.Plugins = []string{"say@0.1.0"}
	ok(lock, "say 0.1.0 "+plugin.Platform)
	lock.Args.Plugins = []string{"nope@0.1.0"}
	fails(lock, exitcode.Failed, "not installed")
	lock.Args.Plugins = []string{"nope"}
	fails(lock, exitcode.Usage, "want NAME@VERSION")

	ok(&operation.List{}, "cmd.run", "say.say", "say.connect", "connect", "local", "Say it")
	show := &operation.Show{}
	for name, want := range map[string][]string{
		"say.say":     {"say.say (local, plugin say)", "not idempotent, timeout 1m0s", "token", "secret", `what to say (default "hi")`, "Output:"},
		"say.there":   {"idempotent, needs _become, may run next to"},
		"say.connect": {"(connect, plugin say)"},
	} {
		show.Args.Name = name
		ok(show, want...)
	}
	show.Args.Name = "nope"
	fails(show, exitcode.Failed, "no operation")

	if err := os.WriteFile("site.star", []byte(site), 0o600); err != nil {
		t.Fatal(err)
	}
	// the plugin needs a setting: installing it did not, running it does
	fails(&inventory.Show{Inventory: []string{"plugin:say"}}, exitcode.Usage, "plugins.say: missing field prefix")
	yaml := "inventory: [plugin:say]\nop_timeout: 30s\nplugins:\n  say:\n    prefix: no\n    key: env:QB_TEST_KEY\n"
	if err := os.WriteFile(config.File, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QB_TEST_KEY", "k3y-value")
	ok(&showconfig.Show{}, "forks", "default", "op_timeout", "30s", "quarterback.yaml:2", "plugins.say.prefix", "no ", "env:QB_TEST_KEY", "sources.say.host", "listed")
	ok(&showconfig.Show{Output: "json"}, `"name": "plugins.say.key"`, `"origin": "quarterback.yaml:6"`)
	ok(&inventory.Show{}, "listed 127.0.0.1 port 1")
	run := func(target string, params ...string) *play.Run {
		c := &play.Run{Params: params, Timeout: "1m", OpTimeout: "1m", Dir: "runs", Output: "json"}
		c.Args.Play = target
		return c
	}
	ok(run("site.star"), `"hosts":["listed"]`, `"text":"no *** hello ***"`, `"op_timeout":"1m0s"`)
	if strings.Contains(b.String(), "t0k3n-value") || strings.Contains(b.String(), "k3y-value") {
		t.Errorf("the token is in the output:\n%s", b.String())
	}
	if m, err := os.ReadDir("runs"); err != nil || len(m) != 1 {
		t.Fatalf("%v, %v", m, err)
	} else if p, err := os.ReadFile("runs/" + m[0].Name() + "/plugins.json"); err != nil || !strings.Contains(string(p), `"sha256"`) {
		t.Errorf("plugins.json: %s, %v", p, err)
	}
	// the error goes to the terminal, not through the event bus
	fails(run("site.star", "text=fail"), exitcode.Failed, "bad token ***")
	fails(run("site.star:reach"), exitcode.Failed, "host listed: cmd.run: dial tcp 127.0.0.1:1")
	lint := &play.Lint{}
	lint.Args.Play = "site.star"
	ok(lint, "ok", "@op//say")
	inv := &inventory.Show{Inventory: []string{"plugin:say"}}
	ok(inv, "listed")
	inv.Inventory = []string{"plugin:nope"}
	fails(inv, exitcode.Usage, `no plugin "nope"`)

	if err := os.WriteFile(config.File, []byte("plugins: {sya: {}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	fails(&showconfig.Show{}, exitcode.Usage, "plugins.sya: the project has no such plugin")
	if err := os.WriteFile(config.File, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fails(&showconfig.Show{}, exitcode.Usage, "want settings")
	fails(run("site.star"), exitcode.Usage, "want settings")
	fails(inv, exitcode.Usage, "want settings")
	if err := os.Remove(config.File); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(plugin.Lockfile, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	fails(&List{}, exitcode.Usage, plugin.Lockfile)
	fails(&operation.List{}, exitcode.Usage, plugin.Lockfile)
	fails(show, exitcode.Usage, plugin.Lockfile)
	fails(run("site.star"), exitcode.Usage, plugin.Lockfile)
	fails(lint, exitcode.Usage, plugin.Lockfile)
	fails(inv, exitcode.Usage, plugin.Lockfile)
}
