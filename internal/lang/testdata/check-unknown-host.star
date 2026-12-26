load("@op//t", "t")
def main(ctx):
    m = t.make(name = "vm1")
    h = host(name = m.out.addr, address = m.out.addr)
    g = host("vm9", m.out.addr)
    wait_for(h)
    a = t.on(h, name = "x")
    b = t.on(ctx.fleet.host("web-00"), name = "x")
    return [h.name, g.address == "", is_known(h), a.skipped, b.changed, is_known(b.out.addr)]
