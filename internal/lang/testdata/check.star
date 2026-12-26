load("@op//t", "t")
def main(ctx):
    m = t.make(name = "vm1")
    s = t.same(name = "vm2")
    r = t.run(name = "x")
    d = t.make(name = m.out.addr)
    n = t.need(name = "y")
    return [m.changed, is_known(m.out.name), is_known(m.out.addr), s.changed, s.out.addr,
            r.skipped, r.changed, is_known(r.out.name), d.skipped, n.skipped, n.ok, ctx.mode]
