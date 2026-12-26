"""Destroys the lab: its machines, volumes, project, network and pool. The
confirmation is a parameter, the name of the project (-p destroy=sidera-lab);
the owner key keeps the plugin from removing what the lab did not make."""

load("@op//lxd", "lxd")
load("//machines.star", "MACHINES", "OWNER", "lab_params")

REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"lxd": "[0.6.0,)"})

PARAMS = lab_params(destroy = param.string())

def main(ctx):
    p = ctx.params
    if p.destroy != p.project:
        fail("destroy = %r: give the name of the project, %r, to destroy the lab" % (p.destroy, p.project))
    lp = lxd.connect(project = p.project, owner = OWNER)
    join([spawn(lambda m: lxd.instance(lp, name = m["name"], type = "virtual-machine", state = "absent"), m) for m in MACHINES])
    for m in MACHINES:
        if "data_disk" in m:
            lxd.storage_volume(lp, pool = p.pool, name = m["name"] + "-data", state = "absent")
    lx = lxd.connect(owner = OWNER)
    lxd.project(lx, name = p.project, state = "absent")
    lxd.network(lx, name = p.network, state = "absent")
    lxd.storage_pool(lx, name = p.pool, state = "absent")
