def main(ctx):
    h = ctx.fleet.host("a")
    es = [attempt(f).error for f in [demo.liar, demo.panics, lambda: demo.content(h, path = "/x"), lambda: demo.hangs(_timeout = "20ms")]]
    return [(e.kind, e.host, e.op) for e in es]
