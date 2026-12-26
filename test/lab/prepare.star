"""Prepares the machines of the lab: what the tests expect to find."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//system", "system")

REQUIRES = requires(sidera = "[0.13.0,)")

# bsdtar or none on some images
PACKAGES = ["tar", "curl", "unzip"]

# getenforce and setenforce: on the hosts of the group selinux only
TOOLS = tools(
    optional = ["getenforce", "setenforce"],
    provides = provides(packages = ["tar", "curl", "unzip", "selinux-policy-targeted"], tools = ["tar", "curl", "unzip"]),
)

def main(ctx):
    def packages(h):
        for name in PACKAGES:
            pkg.package(h, name = name, _become = True)

    def unit(h):
        file.copy(h, src = "files/lab.service", dest = "/etc/systemd/system/lab.service", _become = True)

    def script(h):
        file.copy(h, src = "files/lab.initd", dest = "/etc/init.d/lab", mode = "0755", _become = True)

    # On, as their installers leave it: the images come without it. The first
    # start gives every file a label, and only then can the policy be enforced.
    def selinux(h):
        path = "/etc/systemd/system/lxd-agent.service.d"
        file.directory(h, path = path, _become = True)
        file.copy(h, src = "files/lxd-agent.conf", dest = path + "/selinux.conf", _become = True)
        pkg.package(h, name = "selinux-policy-targeted", _become = True)

        def mode(name):
            file.line(h, path = "/etc/selinux/config", line = "SELINUX=" + name, match = "^SELINUX=", _become = True)

        # left by the package, and removed once the labels are there
        if file.stat(h, path = "/.autorelabel", _become = True).out.exists:
            mode("permissive")
            system.reboot(h, _become = True)
        mode("enforcing")
        cmd.ensure(h, check = '[ "$(getenforce)" = Enforcing ]', script = "setenforce 1", _become = True)

    parallel(ctx.fleet.all(), packages)
    parallel(ctx.fleet.group("selinux"), selinux)
    parallel(ctx.fleet.group("systemd"), unit)
    parallel(ctx.fleet.group("openrc"), script)
