def main(ctx):
    seen = []
    def body(h):
        if h.name == "web-01":
            fail("broken " + h.name)
        return h.name.upper()
    res = parallel(ctx.fleet.group("web"), body, max_fail = 1)
    o = res[ctx.fleet.host("web-01")]
    return struct(
        values = res.values(),
        ok = res.ok().names(),
        failed = res.failed().names(),
        all_ok = res.all_ok,
        n = len(res),
        err = [o.ok, o.error.kind, o.error.message],
        items = [(h.name, out.ok) for h, out in res.items()],
        keys = [h.name for h in res],
        missing = ctx.fleet.host("db-01") in res,
    )
