"""The limits (.specs/sidera-soak.md §3, step 9): outputs over the caps,
500 futures with retry and attempt, 1,000 templates; budget is an entry
that must run out of steps."""

load("@op//cmd", "cmd")

REQUIRES = requires(sidera = "[0.13.0,)")

TOOLS = tools(required = ["head", "tr"])

def main(ctx):
    h = [h for h in ctx.fleet.select("host:soak-a-0")][0]
    big = cmd.query(h, script = "head -c 200000 /dev/zero | tr '\\0' x").out.stdout
    if len(big) > 200000:
        fail("limits: an output larger than it was")
    def flaky(i):
        if i % 7 == 0:
            fail("flaky %d" % i)
        return i

    rs = join([spawn(attempt, flaky, i) for i in range(500)])
    failed = len([r for r in rs if not r.ok])
    if failed != len([i for i in range(500) if i % 7 == 0]):
        fail("limits: %d futures failed" % failed)
    out = [template.render("{{.a}}-{{.b}}", a = str(i), b = "x" * 100) for i in range(1000)]
    if len(out) != 1000:
        fail("limits: templates")
    r = attempt(retry, lambda: fail("always"), attempts = 3, delay = "10ms")
    if r.ok:
        fail("limits: retry of a failure succeeded")
    return {"stdout": len(big), "failed_futures": failed}

def budget(ctx):
    n = 0
    for i in range(100000000):
        n += i
    return n
