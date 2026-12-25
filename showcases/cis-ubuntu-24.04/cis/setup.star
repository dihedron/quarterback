"""Section 1, initial setup: file systems, AppArmor, boot loader, kernel, banners."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("//cis/common.star", "conf", "directory", "put", "settings")

TOOLS = tools(
    required = ["bash", "findmnt", "grep", "ln", "modprobe", "mount", "tr", "update-grub"],
    provides = provides(packages = ["apparmor", "apparmor-utils"], tools = ["aa-enforce", "aa-status", "apparmor_parser"]),
)

# 1.1.1
MODULES = ["cramfs", "freevxfs", "hfs", "hfsplus", "jffs2", "usb-storage"]
MODULES_L2 = ["udf", "firewire-core"]

BANNER = "Authorized users only. All activity may be monitored and reported.\n"

TMP_MOUNT = """# CIS Ubuntu 24.04: /tmp on its own file system. Managed by sidera.
[Unit]
Description=Temporary Directory /tmp
ConditionPathIsSymbolicLink=!/tmp
DefaultDependencies=no
Conflicts=umount.target
Before=local-fs.target umount.target
After=swap.target

[Mount]
What=tmpfs
Where=/tmp
Type=tmpfs
Options=mode=1777,strictatime,nosuid,nodev,noexec,size=50%,nr_inodes=1m

[Install]
WantedBy=local-fs.target
"""

def block_modules(h, title, names):
    """Keeps kernel modules out, and unloads those that nothing uses."""
    lines = []
    for m in names:
        lines += ["install %s /bin/false" % m, "blacklist %s" % m]
    put(h, "/etc/modprobe.d/cis-%s.conf" % title, conf(title, lines))
    cmd.ensure(
        h,
        src = "cis/setup_modules.sh",
        args = names,
        _become = True,
        _name = "unload " + title + " modules",
    )

def filesystems(h, p, mounted):
    """1.1; returns the reasons to restart."""
    modules = MODULES + (MODULES_L2 if p.level > 1 else [])
    if p.level > 1 and not p.containers:
        modules.append("overlay")
    block_modules(h, "filesystems", modules)

    file.line(
        h,
        path = "/etc/fstab",
        line = "tmpfs /dev/shm tmpfs defaults,nodev,nosuid,noexec 0 0",
        match = "^[^#]\\S*\\s+/dev/shm\\s",
        _become = True,
    )
    cmd.ensure(
        h,
        check = 'findmnt -no OPTIONS /dev/shm | grep -qw noexec',
        script = "mount -o remount,nodev,nosuid,noexec /dev/shm",
        _become = True,
        _name = "/dev/shm options",
    )

    # A mount over a /tmp in use hides its files, so it waits for a restart.
    if "/tmp" in mounted:
        return []
    put(h, "/etc/systemd/system/tmp.mount", TMP_MOUNT)
    service.service(h, name = "tmp.mount", enabled = True, daemon_reload = True, _become = True)
    return ["/tmp on tmpfs"]

def apparmor(h, level):
    """1.3. Ubuntu ships profiles marked unconfined, to allow user namespaces to
    single programs. Enforcing them breaks these, so the course takes out those
    whose program is not there, and puts them back once it is."""
    for name in ["apparmor", "apparmor-utils"]:
        pkg.package(h, name = name, _become = True)
    for what in ["disable", "enable"]:
        cmd.ensure(
            h,
            src = "cis/setup_apparmor.sh",
            args = [what],
            _become = True,
            _name = "apparmor: %s unconfined profiles" % what,
        )
    if level > 1:
        cmd.ensure(
            h,
            src = "cis/setup_apparmor_enforce.sh",
            _become = True,
            _name = "apparmor: enforce",
        )

def bootloader(h, p):
    """1.3.1.2, 1.4 and 6.2.1.3: the command line of the kernel and the password of GRUB."""
    args = "apparmor=1 security=apparmor"
    if p.level > 1:
        args += " audit=1 audit_backlog_limit=8192"
    changed = put(h, "/etc/default/grub.d/90-cis.cfg", conf("kernel command line", [
        'GRUB_CMDLINE_LINUX="$GRUB_CMDLINE_LINUX %s"' % args,
    ]))
    if p.grub_password_hash:
        changed = put(h, "/etc/grub.d/01_cis", """#!/bin/sh
cat <<'EOF'
set superusers="root"
password_pbkdf2 root %s
EOF
""" % p.grub_password_hash, mode = "0700") or changed

        # The password protects editing and the console, not a plain start.
        changed = file.replace(
            h,
            path = "/etc/grub.d/10_linux",
            regex = '^CLASS="--class gnu-linux --class gnu --class os"$',
            repl = 'CLASS="--class gnu-linux --class gnu --class os --unrestricted"',
            _become = True,
        ).changed or changed
    if changed:
        cmd.run(h, argv = ["update-grub"], _become = True)
    file.attrs(h, path = "/boot/grub/grub.cfg", mode = "0600", owner = "root", group = "root", _become = True)
    return ["kernel command line"] if changed else []

def processes(h):
    """1.5: address randomisation, ptrace, core dumps."""
    put(h, "/etc/security/limits.d/cis.conf", conf("no core dumps", ["* hard core 0"]))
    directory(h, "/etc/systemd/coredump.conf.d")
    put(h, "/etc/systemd/coredump.conf.d/cis.conf", conf("no core dumps", ["[Coredump]", "Storage=none", "ProcessSizeMax=0"]))
    pkg.package(h, name = "prelink", state = "absent", _become = True)
    pkg.package(h, name = "apport", state = "absent", _become = True)

def banners(h):
    """1.6: no name or version of the system before login."""
    for path in ["/etc/issue", "/etc/issue.net"]:
        put(h, path, BANNER)

def setup(h, p, mounted):
    reasons = filesystems(h, p, mounted)
    apparmor(h, p.level)
    reasons += bootloader(h, p)
    processes(h)
    banners(h)
    return reasons
