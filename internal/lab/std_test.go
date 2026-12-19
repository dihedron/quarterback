//go:build lab

package lab

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dihedron/quarterback/internal/inventory"
	"github.com/dihedron/quarterback/internal/lang"
	"github.com/dihedron/quarterback/internal/plugin"
	"github.com/dihedron/quarterback/internal/std"
	"github.com/dihedron/quarterback/pkg/sdk"
	"github.com/dihedron/quarterback/pkg/sdk/sdktest"
)

// TestStd runs every idempotent operation that changes a host twice on each
// family, in containers with an init system: the first run must change
// something, the second nothing (plan M8).
func TestStd(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hash"), []byte("$6$salt$abcdefghijklmnopqrstuvwxyz0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(root, "a.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "app-1.0/bin/app", Mode: 0o755, Size: 2})
	_, _ = io.WriteString(tw, "hi")
	_, _, _ = tw.Close(), gz.Close(), f.Close()

	gateway := docker(t, "network", "inspect", "bridge", "-f", "{{(index .IPAM.Config 0).Gateway}}")
	lis, err := net.Listen("tcp", gateway+":0")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "data") }))
	_ = srv.Listener.Close()
	srv.Listener = lis
	srv.Start()
	t.Cleanup(srv.Close)                                                           // after the parallel subtests
	const sum = "3a6eb0790f39ac87c94f3856b2dd2c5d110e6811602261a9a923d3bb23adc8b7" // of "data"

	p := std.Plugin(std.Env{Version: "1.0.0", Root: root, RunDir: t.TempDir()})
	for _, family := range []string{"debian", "alma", "alpine"} {
		t.Run(family, func(t *testing.T) {
			t.Parallel()
			image := "quarterback-lab-init-" + family
			docker(t, "build", "-q", "-t", image, "-f", "testdata/init-"+family+".Dockerfile", "testdata")
			id := docker(t, "run", "-d", "--label", "quarterback-lab", "--cgroupns=private", "--cap-add", "SYS_ADMIN",
				"--security-opt", "apparmor=unconfined", "--tmpfs", "/run", "--tmpfs", "/run/lock", image)
			defer func() { _ = exec.Command("docker", "rm", "-f", id).Run() }()
			in := func(script string) string { return docker(t, "exec", id, "sh", "-c", script) }
			if family != "alpine" {
				in("umount /etc/hostname") // docker's; hostnamed replaces the file
				in("for i in $(seq 60); do case $(systemctl is-system-running) in running|degraded) exit 0;; esac; sleep 0.5; done; exit 1")
			}
			in("mkdir /w")
			target := sdktest.Shell{Argv: []string{"docker", "exec", "-i", id}}
			pkg := "jq"
			for _, c := range []struct {
				call  string
				check string // prints "ok" when the change is there
			}{
				{`file.content(h, path = "/w/a", data = "one\ntwo\n", owner = "nobody", mode = "0640")`, `[ "$(stat -c '%U %a' /w/a)" = "nobody 640" ] && echo ok`},
				{`file.copy(h, src = "hash", dest = "/w/b")`, `[ -s /w/b ] && echo ok`},
				{`file.directory(h, path = "/w/d/e", parents = True, mode = "0750")`, `[ "$(stat -c %a /w/d/e)" = 750 ] && echo ok`},
				{`file.attrs(h, path = "/w/d", mode = "4755", owner = "nobody")`, `[ "$(stat -c '%U %a' /w/d)" = "nobody 4755" ] && echo ok`},
				{`file.link(h, path = "/w/l", target = "d")`, `[ -L /w/l ] && echo ok`},
				{`file.absent(h, path = "/w/l")`, `[ ! -L /w/l ] && echo ok`},
				{`file.absent(h, path = "/w/d", recurse = True)`, `[ ! -e /w/d ] && echo ok`},
				{`file.line(h, path = "/w/a", line = "2", match = "^two")`, `[ "$(tail -n 1 /w/a)" = 2 ] && echo ok`},
				{`file.block(h, path = "/w/a", block = "x\ny")`, `[ "$(wc -l </w/a)" -eq 6 ] && echo ok`},
				{`file.replace(h, path = "/w/a", regex = "^one$", repl = "1")`, `[ "$(stat -c '%U %a' /w/a)$(head -n 1 /w/a)" = "nobody 6401" ] && echo ok`},
				{`file.fetch(h, path = "/w/a", dest = "` + family + `")`, `echo ok`},
				{`file.unpack(h, src = "a.tar.gz", dest = "/w/opt", creates = "/w/opt/bin/app", strip = 1)`, `[ "$(/bin/cat /w/opt/bin/app)" = hi ] && echo ok`},
				{`file.download(h, url = "` + srv.URL + `", dest = "/w/c", sha256 = "` + sum + `")`, `[ "$(cat /w/c)" = data ] && echo ok`},
				{`file.download(h, url = "` + srv.URL + `", dest = "/w/t", sha256 = "` + sum + `", via = "target")`, `[ "$(cat /w/t)" = data ] && echo ok`},

				{`user.group(h, name = "ops", gid = 4000)`, `grep -q '^ops:[^:]*:4000:' /etc/group && echo ok`},
				{`user.group(h, name = "extra")`, `grep -q '^extra:' /etc/group && echo ok`},
				{`user.user(h, name = "ann", uid = 4001, group = "ops", groups = ["extra"], shell = "/bin/sh", comment = "Ann B", home = "/home/ann2")`,
					`[ "$(id -u ann) $(id -gn ann)" = "4001 ops" ] && id -nG ann | grep -q extra && [ -d /home/ann2 ] && echo ok`},
				{`user.user(h, name = "ann", groups = [])`, `id -nG ann | grep -q extra || echo ok`},
				{`user.user(h, name = "ann", groups = ["extra"], append = True)`, `id -nG ann | grep -q extra && echo ok`},
				{`user.user(h, name = "ann", password_hash = secret("file:` + root + `/hash"))`, `grep -q '^ann:$6$salt$abc' /etc/shadow && echo ok`},
				{`user.user(h, name = "svc", system = True, create_home = False)`, `[ "$(id -u svc)" -lt 1000 ] && [ ! -e /home/svc ] && echo ok`},
				{`user.user(h, name = "ann", state = "absent", remove_home = True)`, `grep -q '^ann:' /etc/passwd || [ -e /home/ann2 ] || echo ok`},
				{`user.group(h, name = "extra", state = "absent")`, `grep -q '^extra:' /etc/group || echo ok`},

				{`pkg.package(h, name = "` + pkg + `")`, `command -v jq >/dev/null && echo ok`},
				{`pkg.package(h, name = "` + pkg + `", state = "absent")`, `command -v jq >/dev/null || echo ok`},
				{`pkg.package(h, name = "` + pkg + `", state = "latest", update_cache = True)`, `command -v jq >/dev/null && echo ok`},

				{`service.service(h, name = "lab", state = "started", enabled = True)`, `pgrep -f 'sleep infinit[y]' >/dev/null && echo ok`},
				{`service.service(h, name = "lab", daemon_reload = True)`, `echo ok`},
				{`service.service(h, name = "lab", state = "stopped")`, `pgrep -f 'sleep infinit[y]' >/dev/null || echo ok`},
				{`service.service(h, name = "lab", enabled = False)`, `echo ok`},
				{`system.hostname(h, name = "lab-` + family + `.example.com")`, `[ "$(uname -n)" = lab-` + family + `.example.com ] && echo ok`},
			} {
				t.Run(strings.SplitN(c.call, "(", 2)[0], func(t *testing.T) {
					if strings.Contains(c.call, "daemon_reload") {
						if family == "alpine" {
							t.Skip("for systemd")
						}
						in("echo '# new' >>/etc/systemd/system/lab.service")
					}
					sdktest.Idempotent(t, p, target, c.call)
					if got := in(c.check + "; true"); got != "ok" {
						t.Errorf("%s: not there: %q", c.call, got)
					}
				})
			}
			version := in(`jq --version | sed 's/^jq-//'`)
			in("rm -rf /w")
			if left := in("ls -A /tmp | grep qb || true"); left != "" {
				t.Errorf("left behind: %s", left)
			}
			t.Log(gathered(t, p, target, root, version))
		})
	}
}

// gathered runs what only looks, or always changes something.
func gathered(t *testing.T, p *sdk.Plugin, target sdktest.Target, root, version string) string {
	t.Helper()
	dir := t.TempDir()
	src := fmt.Sprintf(`
load("@op//conn", "conn")
load("@op//facts", "facts")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("@op//user", "user")
def main(ctx):
    h = host("a")
    f = facts.gather(h, subsets = ["os", "hardware", "net", "mounts", "packages", "services"]).out
    assert_(not pkg.package(h, name = "jq", version = %q).changed, "version")
    assert_("jq" in f.packages, "packages")
    assert_("lab" in f.services, "services: " + str(f.services))
    assert_(f.net.addresses[0].family == "ipv4", "addresses")
    assert_(f.hardware.cpus > 0, "cpus")
    assert_(len(f.mounts) > 0 and f.mounts[0].type != "", "mounts")
    assert_(attempt(pkg.package, h, name = "no-such-package-at-all").error != None, "a package that does not exist")
    assert_(attempt(service.service, h, name = "nope", state = "started").error.kind == "precondition", "a service that does not exist")
    service.service(h, name = "lab", state = "started")
    service.restart(h, name = "lab")
    service.reload(h, name = "lab")
    assert_(service.service(h, name = "lab").out.active, "active")
    service.service(h, name = "lab", state = "stopped")
    assert_(facts.getent(h, db = "services", key = "ssh").out.fields[:1] != ["x"], "getent")
    return [f.os, conn.ping(h).out.user, len(f.packages)]
`, version)
	file := filepath.Join(dir, "site.star")
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := plugin.Embed(t.Context(), p, plugin.Options{Transport: target, Root: root})
	if err != nil {
		t.Fatal(err)
	}
	defer set.Close()
	l, err := lang.NewLoader(lang.LoaderOptions{Root: dir, Ops: set.Ops})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	prog, err := lang.Load(l, file, "")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventory.NewBuilder().Build()
	if err != nil {
		t.Fatal(err)
	}
	v, err := prog.Run(t.Context(), lang.RunOptions{Inventory: inv, Now: time.Now()})
	if err != nil {
		t.Errorf("%v", err)
		return ""
	}
	return v.String()
}
