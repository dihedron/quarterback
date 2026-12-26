def main(ctx):
    ep = cloud.connect(url = "u", password = secret("env:PW"))
    r = demo.content(ctx.fleet.host("a"), path = "/x", data = "z" * 300000)
    item = cloud.item(ep, name = "x").changed
    dead = attempt(demo.dies).error
    return [r.changed, r.out.size, item, dead.kind, attempt(demo.keypair).ok]
