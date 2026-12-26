def body(h):
    n = 0
    for i in range(800):
        n += i
    return n

def main(ctx):
    return parallel(ctx.fleet.group("web"), body).values()
