load("@op//t", "t")
def main(ctx):
    m = t.make(name = "vm1")
    if m.out.addr:
        pass
    t.same(name = "vm2")
