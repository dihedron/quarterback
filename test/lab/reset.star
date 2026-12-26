"""Returns machines to the baseline: those with a snapshot are restored and
get an empty data disk, the others are removed. lab.star then makes what is
missing and starts them."""

load("@op//local", "local")
load("@op//lxd", "lxd")
load("//machines.star", "OWNER", "SNAPSHOT", "chosen", "instance", "lab_params")

REQUIRES = requires(sidera = "[0.13.0,)", plugins = {"lxd": "[0.6.0,)"})

PARAMS = lab_params()

def main(ctx):
    p = ctx.params
    lx = lxd.connect(project = p.project, owner = OWNER)
    key = local.read(src = ".state/id_ed25519.pub").out.content.strip()
    cloud = local.read(src = "user-data.yaml").out.content
    for m in chosen(p.only):
        name = m["name"]
        if not m.get("snapshot"):
            lxd.instance(lx, name = name, type = "virtual-machine", state = "absent")
            continue
        lxd.instance(lx, name = name, type = "virtual-machine", state = "stopped")
        lxd.restore(lx, instance = name, snapshot = SNAPSHOT)
        if "data_disk" in m:
            # the snapshot does not cover the data disk: off the machine, then
            # gone, and lab.star makes a new, empty one
            user_data = template.render(cloud, key = key, packages = m.get("packages", "sudo, openssh-server"), mirror = m.get("mirror", False))
            config, devices = instance(p, m, user_data)
            devices.pop("data")
            lxd.instance(lx, name = name, type = "virtual-machine", state = "stopped", config = config, devices = devices, exact = True)
            lxd.storage_volume(lx, pool = p.pool, name = name + "-data", state = "absent")
