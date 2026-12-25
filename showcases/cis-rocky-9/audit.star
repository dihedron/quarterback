"""Scores a host against the CIS profile of ComplianceAsCode, with OpenSCAP.

The judge shares nothing with the hardening course: another project wrote the
rules and the checks, and Rocky Linux packages them. The full report goes to
the record of the run.
"""

load("@op//cmd", "cmd")
load("@op//file", "file")
load("@op//pkg", "pkg")

TOOLS = tools(
    required = ["mount", "tr", "unshare"],
    provides = provides(packages = ["openscap-scanner", "scap-security-guide"], tools = ["oscap"]),
)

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
        src = "audit_scan.sh",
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
    return parallel(ctx.fleet.select(ctx.params.hosts), lambda h: audit(h, ctx.params.level)).values()
