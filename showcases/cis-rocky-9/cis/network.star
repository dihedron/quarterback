"""Sections 3 and 4, network: protocols, kernel parameters, firewall."""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")
load("@op//service", "service")
load("//cis/common.star", "conf", "masked", "put", "settings")
load("//cis/setup.star", "block_modules")

SYSCTL = {
    # 1.5
    "kernel.randomize_va_space": 2,
    "kernel.yama.ptrace_scope": 1,
    "fs.suid_dumpable": 0,
    # 3.3
    "net.ipv4.icmp_ignore_bogus_error_responses": 1,
    "net.ipv4.icmp_echo_ignore_broadcasts": 1,
    "net.ipv4.tcp_syncookies": 1,
}

# 3.3, for all interfaces and for new ones
SYSCTL_IPV4 = {
    "accept_redirects": 0,
    "accept_source_route": 0,
    "log_martians": 1,
    "rp_filter": 1,
    "secure_redirects": 0,
    "send_redirects": 0,
}
SYSCTL_IPV6 = {"accept_ra": 0, "accept_redirects": 0, "accept_source_route": 0}

# 4: everything else is dropped. lo is trusted, but not what claims to be lo.
ZONE = """<?xml version="1.0" encoding="utf-8"?>
<!-- CIS Rocky Linux 9: firewall. Managed by quarterback. -->
<zone>
  <short>Public</short>
  <service name="dhcpv6-client"/>
{{- range .ports}}
  <port port="{{.}}" protocol="tcp"/>
{{- end}}
  <forward/>
</zone>
"""

TRUSTED = """<?xml version="1.0" encoding="utf-8"?>
<!-- CIS Rocky Linux 9: firewall. Managed by quarterback. -->
<zone target="ACCEPT">
  <short>Trusted</short>
  <interface name="lo"/>
  <rule family="ipv4">
    <source address="127.0.0.1"/>
    <destination address="127.0.0.1" invert="True"/>
    <drop/>
  </rule>
  <rule family="ipv6">
    <source address="::1"/>
    <destination address="::1" invert="True"/>
    <drop/>
  </rule>
  <forward/>
</zone>
"""

# others FILE: the files that set a parameter of FILE too.
OTHERS = """
keys() { sed -n 's/ = .*//p' "$1" | sed 's/[.]/[.\\/]/g'; }
others() {
	for f in /etc/sysctl.conf /etc/sysctl.d/*.conf; do
		[ -f "$f" ] && [ ! -L "$f" ] && [ "$f" != "$1" ] || continue
		if keys "$1" | sed 's/.*/^[[:space:]]*&[[:space:]]*=/' | grep -qEf - "$f"; then echo "$f"; fi
	done
}
"""

def sysctl(h, p):
    values = dict(SYSCTL)
    for scope in ["all", "default"]:
        for k, v in SYSCTL_IPV4.items():
            values["net.ipv4.conf.%s.%s" % (scope, k)] = v
        for k, v in SYSCTL_IPV6.items():
            values["net.ipv6.conf.%s.%s" % (scope, k)] = v
    if not p.containers:
        values["net.ipv4.ip_forward"] = 0
        values["net.ipv6.conf.all.forwarding"] = 0

    # after 99-sysctl.conf, so that this one has the last word
    path = "/etc/sysctl.d/99-z-cis.conf"
    put(h, path, conf("kernel parameters", settings(values, " = ")))
    cmd.ensure(
        h,
        check = OTHERS + 'if others "$@" | grep -q .; then exit 1; fi',
        script = OTHERS + """
others "$@" | while read -r f; do
	for key in $(keys "$1"); do
		sed -i -E "s|^([[:space:]]*$key[[:space:]]*=)|# cis: \\1|" "$f"
	done
done""",
        args = [path],
        _become = True,
        _name = "kernel parameters set elsewhere",
    )
    cmd.ensure(
        h,
        check = """
grep -v '^#' "$1" | while read -r key _ value; do
	[ "$(sysctl -n "$key")" = "$value" ] || exit 1
done""",
        script = 'sysctl -q -p "$1"',
        args = [path],
        _become = True,
        _name = "load kernel parameters",
    )

def firewall(h, p):
    """4: firewalld, on top of nftables, and not the service of nftables too."""
    for name in ["nftables", "firewalld"]:
        pkg.package(h, name = name, _become = True)

    # the port of this connection is always open, and before firewalld starts
    ports = sorted({n: True for n in [h.port or 22] + p.tcp_ports}.keys())
    changed = put(h, "/etc/firewalld/zones/public.xml", template.render(ZONE, ports = ports), mode = "0600")
    changed = put(h, "/etc/firewalld/zones/trusted.xml", TRUSTED, mode = "0600") or changed
    file.line(h, path = "/etc/firewalld/firewalld.conf", line = "DefaultZone=public", match = "^DefaultZone=", _become = True)
    cmd.query(h, script = "firewall-offline-cmd --check-config", _become = True, _name = "check the zones")
    masked(h, "nftables.service")
    service.service(h, name = "firewalld", state = "started", enabled = True, _become = True)
    if changed:
        service.reload(h, name = "firewalld", _become = True)

def network(h, p):
    if p.level > 1:
        block_modules(h, "protocols", ["dccp", "tipc", "rds", "sctp"])
    sysctl(h, p)
    firewall(h, p)
