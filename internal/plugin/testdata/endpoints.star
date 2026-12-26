def main(ctx):
    ep = cloud.connect(url = "sticky", password = secret("env:PW"), _name = "prod")
    fan = parallel(ctx.fleet.all(), lambda h: cloud.item(ep, name = "x"))
    bad = cloud.connect(url = "u", password = secret("env:BAD"))
    e = attempt(cloud.item, bad, name = "x").error
    return [ep, ep.name, ep.plugin, sorted([r.value.out.connects for _, r in fan.items()]), len(fan.changed()), e.kind, attempt(cloud.item, bad, name = "x").ok]
