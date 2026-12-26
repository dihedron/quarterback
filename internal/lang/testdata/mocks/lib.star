load("@op//t", "t")

def deploy(ctx, hosts):
    for h in hosts:
        r = t.pkg(h, name = "nginx")
        if r.changed:
            t.restart(h)
    return r.out.version
