load("@op//facts", "facts")

REQUIRES = requires(sidera = "[0.13.0,)")

TOOLS = tools(required = ["no-such-tool"])
def main(ctx):
    return parallel(ctx.fleet.all(), lambda h: facts.tools(h, names = ["no-such-tool"]).out.missing).values()
