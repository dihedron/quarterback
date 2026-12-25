"""Section 6, logs and audit: journald, auditd, AIDE."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("//cis/common.star", "conf", "directory", "masked", "put", "settings")

TOOLS = tools(
    required = ["find", "findmnt", "grep", "sort"],
    provides = provides(packages = ["aide", "systemd-journal-remote", "audit", "audispd-plugins"], tools = ["aide", "auditctl", "augenrules"]),
)

AUDITD = {
    "max_log_file": 8,
    "max_log_file_action": "keep_logs",
    "space_left_action": "email",
    "action_mail_acct": "root",
    # CIS wants a host to stop rather than go on without an audit trail
    "admin_space_left_action": "halt",
    "disk_full_action": "halt",
    "disk_error_action": "halt",
}

# 6.3.3: changes of these files are recorded; "/" at the end: of all below
WATCHED = {
    "actions": ["/etc/sudoers", "/etc/sudoers.d/"],
    "maintenance": ["/var/log/sudo.log"],
    "time-change": ["/etc/localtime"],
    "system-locale": [
        "/etc/issue",
        "/etc/issue.net",
        "/etc/hosts",
        "/etc/hostname",
        "/etc/sysconfig/network",
        # both: the checks of ComplianceAsCode want the directory by itself
        "/etc/sysconfig/network-scripts",
        "/etc/sysconfig/network-scripts/",
        "/etc/NetworkManager",
        "/etc/NetworkManager/",
    ],
    "identity": [
        "/etc/group",
        "/etc/passwd",
        "/etc/gshadow",
        "/etc/shadow",
        "/etc/security/opasswd",
        "/etc/nsswitch.conf",
        "/etc/pam.conf",
        "/etc/pam.d/",
    ],
    "session": ["/var/run/utmp", "/var/log/wtmp", "/var/log/btmp"],
    "logins": ["/var/log/lastlog", "/var/run/faillock"],
    "MAC-policy": ["/etc/selinux/", "/usr/share/selinux/"],
}

# the checks of ComplianceAsCode know only the older form of rule for these
OLD_FORM = ["/etc/issue", "/etc/issue.net", "/etc/hosts", "/etc/sysconfig/network", "/etc/selinux/"]

def watches():
    lines = []
    for key, paths in WATCHED.items():
        for path in paths:
            if path in OLD_FORM:
                lines.append("-w %s -p wa -k %s" % (path, key))
                continue
            what = "dir" if path.endswith("/") else "path"
            for arch in ["b32", "b64"]:
                lines.append("-a always,exit -F arch=%s -F %s=%s -F perm=wa -F key=%s" % (arch, what, path, key))
    return lines

AUDIT_TOOLS = ["auditctl", "auditd", "ausearch", "aureport", "autrace", "augenrules"]

def logs(h):
    """6.2: journald keeps the logs on disk. CIS wants one logger, so rsyslog,
    which Rocky Linux enables next to it, goes off."""
    directory(h, "/etc/systemd/journald.conf.d")
    changed = put(h, "/etc/systemd/journald.conf.d/cis.conf", conf("journal", [
        "[Journal]",
        "Storage=persistent",
        "Compress=yes",
        "ForwardToSyslog=no",
    ]))
    if changed:
        service.restart(h, name = "systemd-journald", _become = True)
    masked(h, "systemd-journal-remote.socket")  # no logs of others
    if file.stat(h, path = "/etc/rsyslog.conf", _become = True).out.exists:
        # for who turns it on again
        put(h, "/etc/rsyslog.d/00-cis.conf", conf("modes of the logs", ["$FileCreateMode 0640"]))
        service.service(h, name = "rsyslog", state = "stopped", enabled = False, _become = True)

def audit(h):
    """6.3, level 2; returns the reasons to restart."""
    changed = False
    for line, key in [("%s = %s" % (k, v), k) for k, v in AUDITD.items()]:
        changed = file.line(h, path = "/etc/audit/auditd.conf", line = line, match = "^%s\\s*=" % key, _become = True).changed or changed

    # every program that runs as somebody else
    found = cmd.query(
        h,
        src = "cis/logging_setuid.sh",
        _become = True,
        _timeout = "20m",
        _name = "find setuid programs",
    ).out.stdout.splitlines()
    rules = file.copy(h, src = "files/audit.rules", dest = "/etc/audit/rules.d/50-cis.rules", mode = "0600", _become = True).changed
    rules = put(h, "/etc/audit/rules.d/55-cis-watched.rules", conf("files watched", watches()), mode = "0600") or rules
    rules = put(h, "/etc/audit/rules.d/60-cis-privileged.rules", conf("setuid programs", [
        "-a always,exit -F path=%s -F perm=x -F auid>=1000 -F auid!=unset -k privileged" % path
        for path in found
    ]), mode = "0600") or rules
    rules = put(h, "/etc/audit/rules.d/99-finalize.rules", conf("no change until the next start", ["-e 2"]), mode = "0600") or rules
    for path in file.find(h, root = "/etc/audit/rules.d", glob = "*.rules", _become = True).out.paths:
        file.attrs(h, path = path, mode = "0600", _become = True)
    service.service(h, name = "auditd", state = "started", enabled = True, _become = True)
    if changed:
        # systemd may not restart it: the unit refuses
        cmd.run(h, argv = ["auditctl", "--signal", "reload"], _become = True)
    if not rules:
        return []
    cmd.run(h, argv = ["augenrules"], _become = True)
    return ["audit rules"]

def integrity(h):
    """6.1: AIDE knows every file, and checks them every night."""
    file.block(
        h,
        path = "/etc/aide.conf",
        block = "\n".join(["/usr/sbin/%s p+i+n+u+g+s+b+acl+selinux+xattrs+sha512" % t for t in AUDIT_TOOLS]),
        _become = True,
    )

    cmd.ensure(
        h,
        check = """[ -z "$(find /var/log -type f -perm /u+x,g+wx,o+rwx ! -name '[bw]tmp*' ! -name 'lastlog*' -print -quit)" ]""",
        script = """find /var/log -type f ! -name '[bw]tmp*' ! -name 'lastlog*' | while IFS= read -r f; do chmod u-x,g-wx,o-rwx "$f"; done""",
        _become = True,
        _name = "modes of the logs",
    )

    # last: it records the files as they are now
    cmd.ensure(
        h,
        check = "test -s /var/lib/aide/aide.db.gz",
        script = "aide --init >/dev/null && mv -f /var/lib/aide/aide.db.new.gz /var/lib/aide/aide.db.gz",
        _become = True,
        _timeout = "1h",
        _name = "AIDE database",
    )
    put(h, "/etc/cron.d/cis-aide", conf("check of the files", ["05 4 * * * root /usr/sbin/aide --check"]), mode = "0600")

def logging(h, p):
    # all packages first: the rules of the audit name their setuid programs
    for name in ["aide", "systemd-journal-remote"] + (["audit", "audispd-plugins"] if p.level > 1 else []):
        pkg.package(h, name = name, _become = True)
    logs(h)
    return audit(h) if p.level > 1 else []
