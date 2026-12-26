def main(ctx):
    acc = []
    def body(h):
        acc.append(h.name)
    return parallel(ctx.fleet.group("web"), body, max_fail = "100%").failed().names()
