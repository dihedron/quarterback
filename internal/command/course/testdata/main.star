load("//lib/x.star", "double")

PARAMS = params(n = param.int(default = 1, doc = "how many"), who = param.string())

def main(ctx):
    print("hello " + ctx.params.who)
    return parallel(ctx.fleet.all(), lambda h: double(ctx.params.n)).values()

def broken(ctx):
    fail("on purpose")

def spin(ctx):
    for i in range(1000 * 1000 * 1000 * 1000):
        pass
