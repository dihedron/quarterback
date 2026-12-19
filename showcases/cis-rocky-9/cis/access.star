"""Section 5, access: SSH, sudo, PAM, accounts."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("@op//user", "user")
load("//cis/common.star", "conf", "put", "settings")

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
    """5.2.4: sudo asks for a password. If the one of the inventory is wrong, the
    old rules come back by themselves, or nobody could undo this."""
    user.user(h, name = h.user, password_hash = secret(ref), _become = True)
    if cmd.ensure(
        h,
        check = "if grep -rqE '^[^#]*NOPASSWD' /etc/sudoers /etc/sudoers.d; then exit 1; fi",
        script = """
umask 077
tar -C / -cf /root/cis-sudoers.tar etc/sudoers etc/sudoers.d
systemd-run -q --on-active=2min --unit=cis-sudo-undo tar -C / -xpf /root/cis-sudoers.tar
grep -rlE '^[^#]*NOPASSWD' /etc/sudoers /etc/sudoers.d | while read -r f; do
	sed -i -E '/^[^#]/s/NOPASSWD[[:space:]]*:[[:space:]]*//g' "$f"
done
visudo -cq""",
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

    # A profile of this host's own, as CIS asks: a copy of the one in use, with
    # its features, or of the smallest, which knows local accounts only.
    cmd.ensure(
        h,
        check = """
authselect check
now=$(authselect current --raw)
case $now in custom/*) ;; *) exit 1 ;; esac
for feature; do case " $now " in *" $feature "*) ;; *) exit 1 ;; esac; done""",
        script = """
now=$(authselect current --raw 2>/dev/null) || now=minimal
case $now in
custom/*) ;;
*)
	rm -rf /etc/authselect/custom/cis
	authselect create-profile cis --base-on "${now%% *}"
	features=${now#"${now%% *}"}
	# shellcheck disable=SC2086 # a list of words
	authselect select custom/cis $features --force
	;;
esac
for feature; do authselect enable-feature "$feature"; done
authselect apply-changes""",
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
        check = """
awk -F: -v min="$1" '$2 ~ /^\\$/ && ($5 == "" || $5 > 365 || $4 < min || $7 == "" || $7 > 45) { exit 1 }' /etc/shadow""",
        script = """
awk -F: '$2 ~ /^\\$/ { print $1 }' /etc/shadow | while read -r u; do
	chage --maxdays 365 --mindays "$1" --warndays 7 --inactive 45 "$u"
done""",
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
