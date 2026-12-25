"""Section 2, services: what should not be there, the time, jobs."""

load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("//cis/common.star", "conf", "directory", "put")

TOOLS = tools(
    provides = provides(packages = ["chrony", "postfix"]),
)

# 2.1, servers few hosts need; a host that does names them in keep
SERVERS = [
    "autofs", "avahi", "bind", "bluez", "cups", "cyrus-imapd", "dhcp-server", "dnsmasq", "dovecot", "gdm",
    "httpd", "net-snmp", "nfs-utils", "nginx", "rpcbind", "rsync-daemon", "samba", "squid", "telnet-server",
    "tftp-server", "vsftpd", "xorg-x11-server-common", "ypserv",
]

# 2.2, clients of protocols without encryption
CLIENTS = ["ftp", "openldap-clients", "telnet", "tftp", "ypbind"]

def packages(h, keep, installed):
    for name in SERVERS + CLIENTS:
        if name in installed and name not in keep:
            pkg.package(h, name = name, state = "absent", _become = True)

def clock(h, servers):
    """2.3: one time daemon, with servers of its own."""
    pkg.package(h, name = "chrony", _become = True)
    changed = put(h, "/etc/chrony.conf", conf("time", ["server %s iburst" % s for s in servers] + [
        "driftfile /var/lib/chrony/drift",
        "makestep 1.0 3",
        "rtcsync",
        "keyfile /etc/chrony.keys",
        "leapsectz right/UTC",
        "logdir /var/log/chrony",
    ]))
    file.line(h, path = "/etc/sysconfig/chronyd", line = 'OPTIONS="-F 2 -u chrony"', match = "^OPTIONS=", _become = True)
    service.service(h, name = "chronyd", state = "started", enabled = True, _become = True)
    if changed:
        service.restart(h, name = "chronyd", _become = True)

def jobs(h):
    """2.4: only root reads the tables of cron and says who may use it."""
    service.service(h, name = "crond", state = "started", enabled = True, _become = True)
    file.attrs(h, path = "/etc/crontab", mode = "0600", owner = "root", group = "root", _become = True)
    for name in ["hourly", "daily", "weekly", "monthly", "d"]:
        directory(h, "/etc/cron." + name, mode = "0700")
    for name, group in {"cron": "root", "at": "root"}.items():
        path = "/etc/%s.allow" % name
        if not file.stat(h, path = path, _become = True).out.exists:
            put(h, path, "", mode = "0640")
        file.attrs(h, path = path, mode = "0640", owner = "root", group = group, _become = True)
        file.absent(h, path = "/etc/%s.deny" % name, _become = True)

def mail(h):
    """2.1.22: AIDE and auditd write mail to root; nobody writes to this host."""
    pkg.package(h, name = "postfix", _become = True)
    if file.line(
        h,
        path = "/etc/postfix/main.cf",
        line = "inet_interfaces = loopback-only",
        match = "^inet_interfaces\\s*=",
        _become = True,
    ).changed:
        service.restart(h, name = "postfix", _become = True)

def services(h, p, installed):
    packages(h, p.keep, installed)
    clock(h, p.ntp)
    if p.level > 1:
        mail(h)
    jobs(h)
