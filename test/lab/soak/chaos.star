"""Drift (.specs/sidera-soak.md §3, step 4): the changes the driver chose,
as HOST:ACTION, each undoing part of what soak.star keeps. Actions: rm,
edit, chmod, stop, unpkg, unuser."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("@op//user", "user")

REQUIRES = requires(sidera = "[0.13.0,)")

PARAMS = params(drift = param.list(of = "string", default = []))

def main(ctx):
    by = {h.name: h for h in ctx.fleet.all()}
    done = []
    for d in ctx.params.drift:
        name, action = d.split(":")
        if name not in by:
            fail("chaos: %s is not a host of the soak" % name)
        h = by[name]
        if action == "rm":
            file.absent(h, path = "/srv/soak/conf-1", _become = True)
        elif action == "edit":
            file.content(h, path = "/srv/soak/conf-2", data = "drifted\n", _become = True)
        elif action == "chmod":
            cmd.run(h, argv = ["chmod", "0600", "/srv/soak/conf-3"], _become = True)
        elif action == "stop":
            service.service(h, name = "soak", state = "stopped", _become = True)
        elif action == "unpkg":
            pkg.package(h, name = "tree", state = "absent", _become = True)
        elif action == "unuser":
            user.user(h, name = "soak", state = "absent", _become = True)
        else:
            fail("chaos: unknown action %s" % action)
        done.append(d)
    return done
