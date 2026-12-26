"""The soak's containers (.specs/sidera-soak.md §2): soak-a-N on Alpine and
soak-d-N on Debian, on the lab's network, each with the lab's key for the
user deploy. state = "absent" removes them, and the churn's soak-x-*."""

load("@op//local", "local")
load("@op//lxd", "lxd")

REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"lxd": "[0.6.0,)"})

PARAMS = params(
    project = param.string(default = "sidera-lab"),
    network = param.string(default = "sr-lab"),
    pool = param.string(default = "sidera-lab"),
    subnet = param.string(default = "10.247.0"),
    alpine = param.int(default = 32),
    debian = param.int(default = 16),
    state = param.string(default = "running"),
)

KINDS = {
    "a": {"image": "images:alpine/3.23/cloud", "packages": "doas, openssh-server", "become": "doas", "groups": "openrc", "memory": "128MiB"},
    "d": {"image": "images:debian/12/cloud", "packages": "sudo, openssh-server", "become": "sudo", "groups": "systemd", "memory": "384MiB"},
}

def names(p):
    return [("a", i) for i in range(p.alpine)] + [("d", i) for i in range(p.debian)]

def main(ctx):
    p = ctx.params
    lx = lxd.connect(project = p.project)
    if p.state == "absent":
        for k, i in names(p):
            lxd.instance(lx, name = "soak-%s-%d" % (k, i), state = "absent")
        return None
    key = local.read(src = ".state/id_ed25519.pub").out.content.strip()
    cloud = local.read(src = "files/user-data.yaml").out.content
    join([spawn(container, lx, p, k, i, key, cloud) for k, i in names(p)])
    return len(names(p))

def container(lx, p, k, i, key, cloud):
    m = KINDS[k]
    name = "soak-%s-%d" % (k, i)
    host = 100 + i if k == "a" else 140 + i
    lxd.instance(lx, name = name, type = "container", image = m["image"], state = "running", wait_agent = True, _timeout = "20m",
                 config = {
                     "limits.memory": m["memory"],
                     "limits.cpu": "1",
                     "cloud-init.user-data": template.render(cloud, key = key, packages = m["packages"], mirror = False),
                     "user.sidera.become": m["become"],
                     "user.sidera.groups": m["groups"],
                 },
                 devices = {"root": {"type": "disk", "path": "/", "pool": p.pool, "size": "2GiB"}, "eth0": {"type": "nic", "network": p.network, "name": "eth0", "ipv4.address": "%s.%d" % (p.subnet, host)}})
    for _ in range(3):
        r = attempt(lxd.exec_query, lx, instance = name, argv = ["cloud-init", "status", "--wait"], _timeout = "10m")
        if r.ok and r.value.out.rc in (0, 2):
            return name
    fail("%s: cloud-init did not finish" % name)
