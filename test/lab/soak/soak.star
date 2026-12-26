"""The soak's workload (.specs/sidera-soak.md §3): the same state on every
host, through most of the core operations, one future per host. A second
run changes nothing; after chaos.star, it changes exactly the hosts that
chaos.star touched."""

load("@op//cmd", "cmd")
load("@op//facts", "facts")
load("@op//file", "file")
load("@op//local", "local")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("@op//user", "user")

REQUIRES = requires(sidera = "[0.13.0,)")

TOOLS = tools(required = ["sha256sum"], provides = provides(packages = ["tree"]))

FILES = 5

def main(ctx):
    token = secret("file:.state/token")
    note = local.read(src = "files/note.tmpl").out.content
    hosts = [h for h in ctx.fleet.all()]
    results = join([spawn(converge, h, note, token) for h in hosts])
    return {h.name: r for h, r in zip(hosts, results)}

def converge(h, note, token):
    os = facts.gather(h, subsets = ["os"]).out.os
    user.user(h, name = "soak", system = True, create_home = False, shell = "/bin/false", _become = True)
    file.directory(h, path = "/srv/soak", mode = "0755", _become = True)
    for i in range(FILES):
        file.content(h, path = "/srv/soak/conf-%d" % i, data = "soak %d\n" % i, mode = "0644", _become = True)
    file.content(h, path = "/srv/soak/note", mode = "0644", _become = True,
                 data = template.render(note, name = h.name, groups = ", ".join(h.groups), os = os.id if os != None else "?"))
    pkg.package(h, name = "tree", _become = True)
    if "systemd" in h.groups:
        file.copy(h, src = "files/soak.service", dest = "/etc/systemd/system/soak.service", _become = True)
    else:
        file.copy(h, src = "files/soak.initd", dest = "/etc/init.d/soak", mode = "0755", _become = True)
    service.service(h, name = "soak", state = "started", enabled = True, daemon_reload = "systemd" in h.groups, _become = True)
    # a secret through an operation: the night's logs must never show it
    cmd.ensure(h, check = '[ -f /srv/soak/token.sum ] && [ "$(cat /srv/soak/token.sum)" = "$(printf %s "$TOKEN" | sha256sum | cut -c1-16)" ]',
               script = 'printf %s "$TOKEN" | sha256sum | cut -c1-16 >/srv/soak/token.sum', secret_env = {"TOKEN": token}, _become = True)
    return h.name
