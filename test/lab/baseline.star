"""Saves the snapshot of the machines that keep one, once they are prepared:
stopped, so that the snapshot is clean. lab.star starts them again."""

load("@op//lxd", "lxd")
load("//machines.star", "OWNER", "SNAPSHOT", "chosen", "lab_params")

REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"lxd": "[0.6.0,)"})

PARAMS = lab_params()

def main(ctx):
    p = ctx.params
    lx = lxd.connect(project = p.project, owner = OWNER)
    for m in chosen(p.only):
        name = m["name"]
        if not m.get("snapshot") or lxd.query(lx, path = "/1.0/instances/%s/snapshots/%s" % (name, SNAPSHOT)).out.exists:
            continue
        lxd.instance(lx, name = name, type = "virtual-machine", state = "stopped")
        lxd.snapshot(lx, instance = name, name = SNAPSHOT)
