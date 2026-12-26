def tier(name, n = 1):
    return "%s x%d" % (name, n)

def main(ctx):
    order = serial(ctx.fleet.group("web"), lambda h: h.name, batch = [1, "50%"], pause = "1s", max_fail = 0)
    a = spawn(tier, "db")
    b = spawn(tier, "web", n = 3)
    c = spawn(fail, "no")
    got = join([a, b, c], max_fail = 1)
    return [order.values(), got[0], got[1], got[2].ok, got[2].error.message]
