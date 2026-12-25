"""Section 5, access: SSH, sudo, PAM, accounts."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("@op//user", "user")
load("//cis/common.star", "conf", "put", "settings")

TOOLS = tools(
    required = ["chage", "grep", "sshd", "systemctl", "systemd-run", "tar", "visudo"],
    provides = provides(packages = ["pam", "authselect", "libpwquality"], tools = ["authselect"]),
)

# its algorithms come from the system-wide policy (setup.star)
SSHD = {
    "Banner": "/etc/issue.net",
    "ClientAliveInterval": 300,
    "ClientAliveCountMax": 1,
    "HostbasedAuthentication": "no",
    "IgnoreRhosts": "yes",
    "LoginGraceTime": 60,
    "LogLevel": "VERBOSE",
    "MaxAuthTries": 4,
    "MaxSessions": 10,
    "MaxStartups": "10:30:60",
    "PermitEmptyPasswords": "no",
    "PermitRootLogin": "no",
    "PermitUserEnvironment": "no",
    "UsePAM": "yes",
}
SSHD_L2 = {"DisableForwarding": "yes", "GSSAPIAuthentication": "no"}

SU_GROUP = "sugroup"

def sshd(h, p):
    """5.1"""
    values = dict(SSHD)
    if p.level > 1:
        values.update(SSHD_L2)

    # the user of this connection is always let in
    values["AllowUsers"] = " ".join(sorted({u: True for u in [h.user] + p.ssh_users}.keys()))
    changed = put(h, "/etc/ssh/sshd_config.d/00-cis.conf", conf("SSH server", settings(values)), mode = "0600")
    for path in ["/etc/ssh/sshd_config"] + file.find(h, root = "/etc/ssh/sshd_config.d", glob = "*.conf", _become = True).out.paths:
        file.attrs(h, path = path, mode = "0600", owner = "root", group = "root", _become = True)
    if p.level > 1:
        # it comes later and has no effect, but says the opposite
        changed = file.replace(
            h,
            path = "/etc/ssh/sshd_config.d/50-redhat.conf",
            regex = "(?m)^GSSAPIAuthentication yes$",
            repl = "# cis: GSSAPIAuthentication yes",
            _become = True,
        ).changed or changed
    if changed:
        cmd.query(h, script = "sshd -t", _become = True, _name = "check the configuration of sshd")
        service.reload(h, name = "sshd", _become = True)

def sudo(h):
    """5.2; logged, on a terminal of its own, asking again after 15 minutes."""
    put(h, "/etc/sudoers.d/cis", conf("sudo", [
        "Defaults use_pty",
        'Defaults logfile="/var/log/sudo.log"',
        "Defaults timestamp_timeout=15",
    ]), mode = "0440")
    cmd.query(h, script = "visudo -cq", _become = True, _name = "check sudoers")

    # nobody is in this group, so nobody can use su
    user.group(h, name = SU_GROUP, _become = True)
    file.line(
        h,
        path = "/etc/pam.d/su",
        line = "auth required pam_wheel.so use_uid group=" + SU_GROUP,
        match = "^auth\\s+required\\s+pam_wheel\\.so",
        after = "pam_rootok\\.so",
        _become = True,
    )

def sudo_password(h, ref):
    """5.2.4: sudo asks for a password. If the one of the fleet is wrong, the
    old rules come back by themselves, or nobody could undo this."""
    user.user(h, name = h.user, password_hash = secret(ref), _become = True)
    if cmd.ensure(
        h,
        src = "cis/access_sudo_password.sh",
        _become = True,
        _name = "sudo with a password",
    ).changed:
        # it runs only if sudo took the password
        cmd.sh(h, script = "systemctl stop cis-sudo-undo.timer; rm -f /root/cis-sudoers.tar", _become = True, _name = "keep the new rules")

def pam(h, level):
    """5.3"""
    for name in ["pam", "authselect", "libpwquality"]:
        pkg.package(h, name = name, _become = True)
    put(h, "/etc/security/pwquality.conf", conf("quality of passwords", [
        "minlen = 14",
        "minclass = 4",
        "dcredit = -1",
        "lcredit = -1",
        "ocredit = -1",
        "ucredit = -1",
        "difok = 2",
        "maxrepeat = 3",
        "maxsequence = 3",
        "dictcheck = 1",
        "enforcing = 1",
        "enforce_for_root",
    ]))
    put(h, "/etc/security/faillock.conf", conf("locking of accounts", ["deny = 4", "unlock_time = 900"] + (
        ["even_deny_root", "root_unlock_time = 60"] if level > 1 else []
    )))
    put(h, "/etc/security/pwhistory.conf", conf("no password used before", ["remember = 24", "enforce_for_root"]))

    cmd.ensure(
        h,
        src = "cis/access_authselect.sh",
        args = ["with-faillock", "with-pwhistory", "without-nullok"],
        _become = True,
        _name = "authselect",
    )

def accounts(h, level):
    """5.4: ages of passwords, idle shells, masks."""
    ages = {"PASS_MAX_DAYS": 365, "PASS_WARN_AGE": 7, "UMASK": "027"}
    if level > 1:
        ages["PASS_MIN_DAYS"] = 1
    for k, v in ages.items():
        file.line(h, path = "/etc/login.defs", line = "%s\t%s" % (k, v), match = "^#?\\s*%s\\s" % k, _become = True)
    file.line(h, path = "/etc/default/useradd", line = "INACTIVE=45", match = "^#?\\s*INACTIVE=", _become = True)

    # login.defs is for new users only; an account without a password has no age
    cmd.ensure(
        h,
        src = "cis/access_ages.sh",
        args = [str(1 if level > 1 else 0)],
        _become = True,
        _name = "ages of the passwords there are",
    )
    put(h, "/etc/profile.d/cis.sh", conf("shells", ["umask 027", "typeset -xr TMOUT=900"]))
    file.replace(h, path = "/etc/bashrc", regex = "umask 0[0-7]2\\b", repl = "umask 027", _become = True)
    file.line(h, path = "/etc/profile", line = "umask 027", match = "^umask\\s", _become = True)

def access(h, p):
    sshd(h, p)
    sudo(h)
    pam(h, p.level)
    if p.sudo_password_hash:
        sudo_password(h, p.sudo_password_hash)
    if p.root_password_hash:
        user.user(h, name = "root", password_hash = secret(p.root_password_hash), _become = True)
    accounts(h, p.level)
