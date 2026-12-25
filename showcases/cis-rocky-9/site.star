"""Hardens Rocky Linux 9 after the CIS Benchmark of Red Hat Enterprise Linux 9 v2.0.0, server profile, level 1 or 2.

Read README.md first: it says what the course refuses to guess.
"""

load("@op//cmd", "cmd")
load("@op//facts", "facts")
load("@op//system", "system")
load("//cis/access.star", "access")
load("//cis/logging.star", "integrity", "logging")
load("//cis/maintenance.star", "findings", "maintenance")
load("//cis/network.star", "network")
load("//cis/services.star", "services")
load("//cis/setup.star", "setup")
load("//cis/storage.star", "storage")

TOOLS = tools(
    required = ["getenforce"],
)

PARAMS = params(
    hosts = param.string(default = "host:*", doc = "the hosts to harden"),
    level = param.int(default = 1, doc = "CIS level: 1, or 2 for both"),
    ssh_users = param.list(of = "string", default = [], doc = "users let in by SSH, besides the one that connects"),
    tcp_ports = param.list(of = "int", default = [], doc = "ports to open, besides the one of SSH"),
    keep = param.list(of = "string", default = [], doc = "packages of section 2 that the hosts need, such as nginx"),
    containers = param.bool(default = False, doc = "the hosts run containers: keep forwarding and overlayfs"),
    ntp = param.list(of = "string", default = ["%d.rocky.pool.ntp.org" % i for i in range(4)], doc = "time servers"),
    grub_password_hash = param.string(default = "", doc = "what grub2-mkpasswd-pbkdf2 prints; none: no password"),
    disk = param.string(default = "", doc = "an empty disk for /home and /var (1.1.2); it needs reboot = true"),
    sudo_password_hash = param.string(default = "", doc = "reference to the hash of a password for the user that connects, such as env:HASH; sudo then asks for it, and the fleet needs become_password"),
    root_password_hash = param.string(default = "", doc = "reference to the hash of a password for root, such as env:HASH, for the console"),
    reboot = param.bool(default = False, doc = "restart the hosts whose changes need it"),
)

def harden(h, p):
    f = facts.gather(h, subsets = ["os", "mounts", "packages"]).out
    if f.os.id != "rocky" or not f.os.version.startswith("9."):
        fail("%s runs %s %s: this course is for Rocky Linux 9" % (h.name, f.os.id, f.os.version))
    if not h.user or h.user == "root":
        fail("%s: connect as a user with sudo: the course closes SSH to root" % h.name)

    # Without SELinux the files have no labels, and the policy would lock
    # everybody out, also the one that a package turns on at the next start.
    if cmd.query(h, script = "getenforce", _become = True).out.stdout.strip() == "Disabled":
        fail("%s: SELinux is off: start the host once in permissive mode, to label its files, and run this again" % h.name)
    mounted = [m.path for m in f.mounts]

    # first: it copies what the host has
    if storage(h, p.disk, mounted):
        mounted = [m.path for m in facts.gather(h, subsets = ["mounts"]).out.mounts]
    reasons = setup(h, p, mounted)
    services(h, p, f.packages)
    network(h, p)
    access(h, p)
    reasons += logging(h, p)
    maintenance(h)
    integrity(h)
    if reasons and p.reboot:
        system.reboot(h, _become = True)
        reasons = []
    return {"restart_for": reasons, "left_to_people": findings(h, p, mounted)}

def main(ctx):
    p = ctx.params
    assert_(p.level in [1, 2], "level: want 1 or 2")
    assert_(p.reboot or not p.disk, "disk: it needs reboot = true, /var moves while the host restarts")
    done = parallel(ctx.fleet.select(p.hosts), lambda h: harden(h, p))
    return {h.name: r.value for h, r in done.items()}
