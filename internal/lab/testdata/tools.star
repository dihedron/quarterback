load("@op//facts", "facts")

REQUIRES = requires(sidera = "[0.13.0,)")

TOOLS = tools(required = ["uname"], optional = ["no-such-tool"])
def main(ctx):
    return sorted(parallel(ctx.fleet.all(), lambda h: (h.name, facts.tools(h, names = ["sh", "uname", "no-such-tool"]).out.missing)).values())
