def main(ctx):
    inv = ctx.fleet
    web = inv.group("web")
    db = inv.select("group:db")
    h = inv.host("db-01")
    both = web | db
    return struct(
        run_id = ctx.run_id,
        groups = inv.groups,
        limit = inv.limit,
        web = web.names(),
        all = len(inv.all()),
        both = [x.name for x in both],
        inter = len(both & db),
        minus = (both - db).names(),
        has = h in db and not (h in web),
        attrs = [h.name, h.address, h.port, h.user, h.become, h.groups, h.vars["role"], h.runtime, h.transport],
        pw = h.vars["pw"].ref,
        same = inv.host("db-01") == h,
        truth = [bool(web), bool(inv.select("var:nope exists"))],
        index = web[1].name,
        str = str(db),
    )
