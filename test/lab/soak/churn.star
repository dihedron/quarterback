"""Plugin churn (.specs/sidera-soak.md §3, step 8): N small containers
soak-x-* made, then removed, through the LXD plugin."""

load("@op//lxd", "lxd")

REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"lxd": "[0.6.0,)"})

PARAMS = params(
    project = param.string(default = "sidera-lab"),
    pool = param.string(default = "sidera-lab"),
    network = param.string(default = "sr-lab"),
    subnet = param.string(default = "10.247.0"),
    count = param.int(default = 5),
    state = param.string(default = "running"),
)

def main(ctx):
    p = ctx.params
    lx = lxd.connect(project = p.project)
    for i in range(p.count):
        # the address is declared up front: the fleet source lists these
        # instances too, and refuses one that has no address yet
        ip = "%s.%d" % (p.subnet, 190 + i)
        lxd.instance(lx, name = "soak-x-%d" % i, type = "container", image = "images:alpine/3.23", state = p.state,
                     config = {"limits.memory": "64MiB", "user.sidera.address": ip},
                     devices = {"root": {"type": "disk", "path": "/", "pool": p.pool, "size": "1GiB"},
                                "eth0": {"type": "nic", "network": p.network, "name": "eth0", "ipv4.address": ip}})
    return p.count
