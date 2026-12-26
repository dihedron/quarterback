def main(ctx):
    a = ctx.fleet.host("a")
    r = [demo.content(a, path = "/etc//x", data = "hi", _name = "label", _become = "www") for _ in range(2)]
    fan = parallel(ctx.fleet.all(), lambda h: demo.content(h, path = "/y-" + h.name, data = "" if h.name == "b" else "1"))
    cond = demo.keypair()
    return [(x.ok, x.changed, x.skipped, x.out.size, x.diff, x.host.name, x.op) for x in r] + [
        fan.any_changed, fan.changed().names(), cond.changed, cond.host, type(cond.out.private), cond.out.private.ref]
