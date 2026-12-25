"""Section 1.1.2: file systems of their own, on an empty second disk."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//system", "system")

TOOLS = tools(
    required = ["blkid", "journalctl", "lsblk", "mkfs.ext4", "mktemp", "mount", "sync", "systemctl", "tar", "tr", "umount", "wipefs"],
    provides = provides(packages = ["lvm2"], tools = ["lvcreate", "pvcreate", "vgcreate", "vgs"]),
)

# mount point: volume, share of the disk in percent, options
VOLUMES = {
    "/home": ("home", 10, "nodev,nosuid"),
    "/var": ("var", 55, "nodev,nosuid"),
    "/var/tmp": ("var_tmp", 10, "nodev,nosuid,noexec"),
    "/var/log": ("log", 15, "nodev,nosuid,noexec"),
    "/var/log/audit": ("audit", 10, "nodev,nosuid,noexec"),
}

def storage(h, disk, mounted):
    """Moves /home and /var to volumes of disk, and restarts; true if it did."""
    missing = [path for path in VOLUMES if path not in mounted]
    if not disk or not missing:
        return False
    if len(missing) != len(VOLUMES):
        fail("%s: some of %s are mounted already: finish it by hand" % (h.name, ", ".join(VOLUMES.keys())))
    pkg.package(h, name = "lvm2", _become = True)
    cmd.ensure(
        h,
        src = "cis/storage_group.sh",
        args = [disk],
        _become = True,
        _name = "volume group",
    )
    for path, (name, share, _) in VOLUMES.items():
        cmd.ensure(
            h,
            check = '[ "$(blkid -o value -s TYPE "/dev/cis/$1")" = ext4 ]',
            script = '[ -e "/dev/cis/$1" ] || lvcreate -q -n "$1" -l "$2%VG" cis; mkfs.ext4 -q "/dev/cis/$1"',
            args = [name, str(share)],
            _become = True,
            _name = "volume for " + path,
        )
    cmd.sh(
        h,
        src = "cis/storage_copy.sh",
        args = ["%s=%s" % (name, path) for path, (name, _, _) in VOLUMES.items()],
        _become = True,
        _timeout = "1h",
        _name = "copy /home and /var",
    )
    for path, (name, _, options) in VOLUMES.items():
        file.line(
            h,
            path = "/etc/fstab",
            line = "/dev/cis/%s %s ext4 defaults,%s 0 2" % (name, path, options),
            match = "^[^#]\\S*\\s+%s\\s" % path,
            _become = True,
        )

    # at once: what is written to the old places from now on is lost
    system.reboot(h, _become = True)
    return True
