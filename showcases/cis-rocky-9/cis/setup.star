"""Section 1, initial setup: file systems, SELinux, boot loader, cryptography, kernel, banners."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("//cis/common.star", "conf", "directory", "put", "settings")

# 1.1.1
MODULES = ["cramfs", "freevxfs", "hfs", "hfsplus", "jffs2", "usb-storage"]
MODULES_L2 = ["squashfs", "udf", "firewire-core"]

BANNER = "Authorized users only. All activity may be monitored and reported.\n"

TMP_MOUNT = """# CIS Rocky Linux 9: /tmp on its own file system. Managed by quarterback.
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
        check = """
for m; do
	if grep -q "^$(printf %s "$m" | tr - _) .* 0 - " /proc/modules; then exit 1; fi
done""",
        script = 'for m; do modprobe -r "$m" || :; done',
        args = names,
        _become = True,
        _name = "unload " + title + " modules",
    )

def filesystems(h, p, mounted):
    """1.1; returns the reasons to restart."""
    modules = MODULES + (MODULES_L2 if p.level > 1 else [])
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

def selinux(h, level):
    """1.3"""
    for name in ["libselinux", "selinux-policy-targeted"]:
        pkg.package(h, name = name, _become = True)
    for name in ["mcstrans", "setroubleshoot"]:
        pkg.package(h, name = name, state = "absent", _become = True)
    if level == 1:
        return
    file.line(h, path = "/etc/selinux/config", line = "SELINUX=enforcing", match = "^SELINUX=", _become = True)
    cmd.ensure(
        h,
        check = '[ "$(getenforce)" = Enforcing ]',
        script = "setenforce 1",
        _become = True,
        _name = "enforce SELinux",
    )

def bootloader(h, p):
    """1.4 and 6.3.1: the password of GRUB and the command line of the kernel."""
    if p.grub_password_hash:
        # it protects editing and the console, not a plain start
        put(h, "/boot/grub2/user.cfg", "GRUB2_PASSWORD=%s\n" % p.grub_password_hash, mode = "0600")
    for path in ["/boot/grub2/grub.cfg", "/boot/grub2/grubenv"]:
        if file.stat(h, path = path, _become = True).out.exists:
            file.attrs(h, path = path, mode = "0600", owner = "root", group = "root", _become = True)
    if p.level == 1:
        return []
    changed = cmd.ensure(
        h,
        check = r"""
for k in $(grubby --info=ALL | sed -n 's/^kernel="\(.*\)"/\1/p'); do
	for arg; do
		grubby --info="$k" | grep '^args=' | grep -qF -- "$arg"
	done
done
for arg; do grep '^GRUB_CMDLINE_LINUX=' /etc/default/grub | grep -qF -- "$arg"; done""",
        script = r"""
grubby --update-kernel=ALL --args="$*"
grep -q '^GRUB_CMDLINE_LINUX=' /etc/default/grub || echo 'GRUB_CMDLINE_LINUX=""' >>/etc/default/grub
for arg; do
	grep '^GRUB_CMDLINE_LINUX=' /etc/default/grub | grep -qF -- "$arg" ||
		sed -i "s/^\(GRUB_CMDLINE_LINUX=\"[^\"]*\)\"/\1 $arg\"/" /etc/default/grub
done""",
        args = ["audit=1", "audit_backlog_limit=8192"],
        _become = True,
        _name = "kernel command line",
    ).changed
    return ["kernel command line"] if changed else []

# 1.6: modules of the system-wide policy of cryptography, which sshd follows
CRYPTO = {
    "NO-SSHCBC": "cipher@SSH = -*-CBC",
    "NO-SSHWEAKCIPHERS": "cipher@SSH = -3DES-CBC -AES-128-CBC -AES-192-CBC -AES-256-CBC -CHACHA20-POLY1305",
    "NO-SSHWEAKMACS": "mac@SSH = -HMAC-MD5* -UMAC-64* -UMAC-128*",
    "NO-WEAKMAC": "mac = -*-128*",
    "NO-RPMSHA1": "hash@rpm = -SHA1",
}

def crypto(h):
    changed = False
    for name, rule in CRYPTO.items():
        changed = put(h, "/etc/crypto-policies/policies/modules/%s.pmod" % name, conf("cryptography", [rule])) or changed
    want = ":".join(["DEFAULT", "NO-SHA1"] + CRYPTO.keys())
    if cmd.ensure(
        h,
        check = '[ "$(update-crypto-policies --show)" = "$1" ]',
        script = 'update-crypto-policies --set "$1"',
        args = [want],
        _become = True,
        _name = "policy of cryptography",
    ).changed:
        service.restart(h, name = "sshd", _become = True)
    elif changed:
        cmd.run(h, argv = ["update-crypto-policies"], _become = True)
        service.restart(h, name = "sshd", _become = True)

def target(h):
    """2.1: no graphical login."""
    cmd.ensure(
        h,
        check = '[ "$(systemctl get-default)" = multi-user.target ]',
        script = "systemctl set-default multi-user.target",
        _become = True,
        _name = "no graphical login",
    )

def processes(h):
    """1.5: address randomisation, ptrace, core dumps."""
    put(h, "/etc/security/limits.d/cis.conf", conf("no core dumps", ["* hard core 0"]))
    directory(h, "/etc/systemd/coredump.conf.d")
    put(h, "/etc/systemd/coredump.conf.d/cis.conf", conf("no core dumps", ["[Coredump]", "Storage=none", "ProcessSizeMax=0"]))

def banners(h):
    """1.7: no name or version of the system before login."""
    for path in ["/etc/issue", "/etc/issue.net"]:
        put(h, path, BANNER)

def setup(h, p, mounted):
    reasons = filesystems(h, p, mounted)
    selinux(h, p.level)
    reasons += bootloader(h, p)
    crypto(h)
    target(h)
    processes(h)
    banners(h)
    return reasons
