"""Builds the lab of virtual machines, or completes a partial one, and starts
it: the LXD objects, the machines with cloud-init, and the host keys, read
through LXD's agent, in known_hosts (.specs/sidereal-lab.md)."""

load("@op//local", "local")
load("@op//lxd", "lxd")
load("//machines.star", "OWNER", "chosen", "instance", "lab_params")

PARAMS = lab_params()

def main(ctx):
    p = ctx.params
    lx = lxd.connect(owner = OWNER)
    lxd.storage_pool(lx, name = p.pool, driver = "dir", source = p.storage)
    lxd.network(lx, name = p.network, config = {
        "ipv4.address": p.subnet + ".1/24",
        "ipv4.nat": "true",
        "ipv6.address": "none",
        "dns.domain": "sidereal.lab",
    })
    lxd.project(lx, name = p.project, features = {"images": False, "profiles": True})

    lp = lxd.connect(project = p.project, owner = OWNER)
    key = local.read(src = ".state/id_ed25519.pub").out.content.strip()
    cloud = local.read(src = "user-data.yaml").out.content
    listening = local.read(src = "files/listening.sh").out.content
    machines = chosen(p.only)
    keys = join([spawn(machine, lp, p, m, key, cloud, listening) for m in machines])
    lines = ["%s.%d %s\n" % (p.subnet, m["host"], k) for m, k in zip(machines, keys)]
    local.write(dest = p.known_hosts, content = "".join(lines), mode = "0600", overwrite = True)

def machine(lx, p, m, key, cloud, listening):
    name = m["name"]
    if "data_disk" in m:
        lxd.storage_volume(lx, pool = p.pool, name = name + "-data", content_type = "block", size = m["data_disk"])
    user_data = template.render(cloud, key = key, packages = m.get("packages", "sudo, openssh-server"), mirror = m.get("mirror", False))
    config, devices = instance(p, m, user_data)
    lxd.instance(lx, name = name, type = "virtual-machine", image = m["image"], config = config, devices = devices,
                 state = "running", wait_agent = True)

    # Arch restarts once in its first start, which cuts the answer short; 2 is
    # done, with warnings
    done = False
    for _ in range(3):
        r = attempt(lxd.exec, lx, instance = name, argv = ["cloud-init", "status", "--wait"])
        if r.ok and r.value.out.rc in (0, 2):
            done = True
            break
        lxd.instance(lx, name = name, type = "virtual-machine", state = "running", wait_agent = True)
    if not done:
        fail("%s: cloud-init did not finish: lab.sh ssh %s cat /var/log/cloud-init-output.log" % (name, name))

    up = lxd.exec(lx, instance = name, argv = ["sh", "-c", listening]).out
    if up.rc != 0:
        fail("%s: %s" % (name, up.stderr.strip()))
    # a restored disk takes its whole size in the pool until it is trimmed
    attempt(lxd.exec, lx, instance = name, argv = ["fstrim", "/"])

    pub = lxd.file_get(lx, instance = name, path = "/etc/ssh/ssh_host_ed25519_key.pub").out.content
    return " ".join(pub.split()[:2])
