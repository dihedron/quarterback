"""Tests of audit.star: how it reads the scan, and when it fetches the content.

sidera course test showcases/cis-ubuntu-24.04
"""

load("//audit.star", "CONTENT", "audit")

SCAN = """pass rule_a
fail rule_c
pass rule_b
fail rule_b2
error rule_d
notapplicable rule_e
"""

def scanned(content_there):
    mock.op("pkg.package")
    mock.op("file.stat", returns = {"exists": content_there})
    mock.op("file.directory", changed = True)
    mock.op("file.download", changed = True)
    mock.op("cmd.ensure", changed = True)
    mock.op("cmd.query", returns = {"stdout": SCAN})
    mock.op("file.fetch")

def test_score(ctx):
    scanned(True)
    r = audit(host("h1"), 2)
    assert.eq(r["score"], "2 of 4")
    assert.eq(r["failed"], ["rule_b2", "rule_c"])
    assert.eq(r["unknown"], ["rule_d"])
    assert.eq(mock.calls("cmd.query")[0].args["args"], ["/var/lib/cis-audit", "2", CONTENT])

def test_content_fetched_once(ctx):
    scanned(True)
    audit(host("h1"), 1)
    assert.eq(mock.calls("file.download"), [])
    scanned(False)
    audit(host("h1"), 1)
    assert.eq(len(mock.calls("file.download")), 1)
    assert.eq(mock.calls("file.download")[0].args["sha256"], "9537dee6d6a8e64d4869a5d6b3acb2ed0a2748230ac671c9800bc9304621fd03")

def test_packages_as_root(ctx):
    scanned(True)
    audit(host("h1"), 1)
    names = [c.args["name"] for c in mock.calls("pkg.package")]
    assert.eq(names, ["openscap-scanner", "unzip"])
    assert.eq([c.options["_become"] for c in mock.calls("pkg.package")], ["root", "root"])
