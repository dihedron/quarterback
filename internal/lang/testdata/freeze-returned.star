def main(ctx):
    def body(h):
        mine = [h.name]
        mine.append("x")
        return mine
    out = parallel(ctx.fleet.group("web"), body).values()
    attempt(lambda: out[0].append(1))
    return attempt(lambda: out[0].append(1)).error.message
