"""Section 7, maintenance: modes of system files, and what a person must judge."""

load("@op//cmd", "cmd")
load("@op//file", "file")

TOOLS = tools(
    required = ["find", "findmnt", "grep", "ps", "sort", "uniq"],
)

FILES = {
    "/etc/passwd": ("0644", "root"),
    "/etc/passwd-": ("0644", "root"),
    "/etc/group": ("0644", "root"),
    "/etc/group-": ("0644", "root"),
    "/etc/shadow": ("0000", "root"),
    "/etc/shadow-": ("0000", "root"),
    "/etc/gshadow": ("0000", "root"),
    "/etc/gshadow-": ("0000", "root"),
    "/etc/shells": ("0644", "root"),
    "/etc/security/opasswd": ("0600", "root"),
}

PARTITIONS = ["/home", "/var", "/var/tmp", "/var/log", "/var/log/audit"]

def maintenance(h):
    for path, (mode, group) in FILES.items():
        if file.stat(h, path = path, _become = True).out.exists:
            file.attrs(h, path = path, mode = mode, owner = "root", group = group, _become = True)

    # 7.2.10: nobody else writes or reads the dot files of a user
    cmd.ensure(
        h,
        src = "cis/maintenance_dotfiles.sh",
        _become = True,
        _name = "modes of the dot files",
    )

def findings(h, p, mounted):
    """What is left to people, one line each."""
    left = ["no file system of its own (1.1.2): " + m for m in PARTITIONS if m not in mounted]
    if not p.grub_password_hash:
        left.append("no boot loader password (1.4.1): set grub_password_hash")
    if not p.root_password_hash:
        left.append("no password for root (5.4.2.4), if it has none yet: set root_password_hash")
    return left + cmd.query(h, src = "cis/maintenance_findings.sh", _become = True, _timeout = "20m", _name = "look for what people must judge").out.stdout.splitlines()
