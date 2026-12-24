"""Plugin churn (.specs/sidera-soak.md §3, step 8): N small containers
soak-x-* made, then removed, through the LXD plugin."""

load("@op//lxd", "lxd")

PARAMS = params(
    project = param.string(default = "sidera-lab"),
    pool = param.string(default = "sidera-lab"),
    count = param.int(default = 5),
    state = param.string(default = "running"),
)

def main(ctx):
    p = ctx.params
    lx = lxd.connect(project = p.project)
    for i in range(p.count):
        lxd.instance(lx, name = "soak-x-%d" % i, type = "container", image = "images:alpine/3.23", state = p.state,
                     config = {"limits.memory": "64MiB"}, devices = {"root": {"type": "disk", "path": "/", "pool": p.pool, "size": "1GiB"}})
    return p.count
