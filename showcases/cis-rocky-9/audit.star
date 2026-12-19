"""Scores a host against the CIS profile of ComplianceAsCode, with OpenSCAP.

The judge shares nothing with the hardening play: another project wrote the
rules and the checks, and Rocky Linux packages them. The full report goes to
the record of the run.
"""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")

PARAMS = params(
    hosts = param.string(default = "host:*", doc = "the hosts to score"),
    level = param.int(default = 2, doc = "CIS level: 1 or 2"),
)

DIR = "/var/lib/cis-audit"
CONTENT = "/usr/share/xml/scap/ssg/content/ssg-rl9-ds.xml"
PROFILES = {1: "cis_server_l1", 2: "cis"}

def audit(h, level):
    for name in ["openscap-scanner", "scap-security-guide"]:
        pkg.package(h, name = name, _become = True)
    file.directory(h, path = DIR, mode = "0700", _become = True)

    # 2: some rules failed, which is an answer
    out = cmd.query(
        h,
        script = """
cd "$1"
# some checks are programs unpacked in /tmp, which a hardened host mounts noexec:
# a /tmp of its own, for this process only
unshare -m sh -c 'mount -t tmpfs tmpfs /tmp && exec "$@"' - \\
	oscap xccdf eval --profile "xccdf_org.ssgproject.content_profile_$2" \\
	--results results.xml --report report.html "$3" 2>/dev/null |
	tr -d '\\r' |
	awk '$1 == "Rule" { sub(/.*content_rule_/, "", $2); r = $2 } $1 == "Result" { print $2, r }'
""",
        args = [DIR, PROFILES[level], CONTENT],
        _become = True,
        _timeout = "20m",
    ).out.stdout
    file.fetch(h, path = DIR + "/report.html", _become = True)

    rules = {}
    for line in out.splitlines():
        result, rule = line.split(" ", 1)
        rules.setdefault(result, []).append(rule)
    passed, failed = len(rules.get("pass", [])), sorted(rules.get("fail", []))
    return {
        "passed": passed,
        "failed": failed,
        "unknown": sorted(rules.get("error", []) + rules.get("unknown", [])),
        "score": "%d of %d" % (passed, passed + len(failed)),
    }

def main(ctx):
    assert_(ctx.params.level in PROFILES, "level: want 1 or 2")
    return parallel(ctx.inventory.select(ctx.params.hosts), lambda h: audit(h, ctx.params.level)).values()
